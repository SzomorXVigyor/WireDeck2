package alarm

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/models"
)

// slowInsertRepo blocks InsertEvent so a concurrent state change can land mid-evaluation.
type slowInsertRepo struct {
	*memRepo
	entered chan struct{}
	release chan struct{}
}

func (r *slowInsertRepo) InsertEvent(ctx context.Context, evt *models.AlarmEvent) error {
	close(r.entered)
	<-r.release
	return r.memRepo.InsertEvent(ctx, evt)
}

// A rule deactivated (or a site dropped) while its triggering event is being inserted must not end up latched as
// ACTIVE: nothing would ever evaluate or clear it again.
func TestEvaluateDoesNotRelatchAfterConcurrentInvalidation(t *testing.T) {
	cases := map[string]func(e *Engine, rule models.AlarmRule){
		"rule deactivated": func(e *Engine, r models.AlarmRule) { e.HandleRuleDeactivated(context.Background(), r.ID) },
		"site dropped":     func(e *Engine, r models.AlarmRule) { e.DropSiteActiveAlarms(context.Background(), r.SiteID) },
	}
	for name, invalidate := range cases {
		t.Run(name, func(t *testing.T) {
			rule := models.AlarmRule{
				ID: uuid.New(), SiteID: uuid.New(), RegisterMappingID: uuid.New(),
				Name: "Overtemp", Condition: models.AlarmCondGT, Threshold: 80,
				Severity: models.AlarmSeverityCritical, IsActive: true,
			}
			repo := &slowInsertRepo{memRepo: newMemRepo(rule), entered: make(chan struct{}), release: make(chan struct{})}
			eng := NewEngine(repo, nil, nil, nil)
			if err := eng.ReloadRules(context.Background()); err != nil {
				t.Fatal(err)
			}

			done := make(chan struct{})
			go func() {
				v := 100.0
				eng.EvaluateSample(context.Background(), models.RegisterMapping{ID: rule.RegisterMappingID, Name: "T"}, "GOOD", &v, time.Now())
				close(done)
			}()
			<-repo.entered
			invalidate(eng, rule)
			close(repo.release)
			<-done

			if eng.HasSiteActiveOrPending(rule.SiteID) {
				t.Fatal("stale write-back re-latched an alarm after invalidation")
			}
			repo.mu.Lock()
			defer repo.mu.Unlock()
			for _, ev := range repo.events {
				if ev.State == models.AlarmStateActive {
					t.Fatalf("raced event left ACTIVE in the store: %+v", ev.ID)
				}
			}
		})
	}
}
