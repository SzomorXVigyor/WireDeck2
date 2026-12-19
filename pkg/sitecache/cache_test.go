package sitecache

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
)

// Limits come only from the runtime-state sync; concurrent authz lookups must not race with it (run with -race).
func TestSiteLimitsFromSync(t *testing.T) {
	siteID := uuid.New()
	maxRegs := 100
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/authz") {
			_ = json.NewEncoder(w).Encode(internalclient.SiteAuthzResponse{SiteID: siteID, Allowed: true})
			return
		}
		_ = json.NewEncoder(w).Encode([]internalclient.SiteRuntimeState{
			{SiteID: siteID, IsActive: true, Limits: internalclient.SiteLimits{MaxRegisters: &maxRegs}},
		})
	}))
	defer srv.Close()

	c := New(internalclient.NewHTTPClient(srv.URL, "x", time.Second), func(uuid.UUID, internalclient.SiteRuntimeState, internalclient.SiteRuntimeState) {})
	if _, ok := c.GetSiteLimitsChecked(siteID); ok {
		t.Fatal("expected ok=false before first sync")
	}

	ctx := context.Background()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 20 {
			c.SyncRuntimeStates(ctx)
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			_, _ = c.CheckAuthz(ctx, siteID, uuid.New())
		}
	}()
	wg.Wait()

	lim, ok := c.GetSiteLimitsChecked(siteID)
	if !ok || lim.MaxRegisters == nil || *lim.MaxRegisters != 100 {
		t.Fatalf("expected synced maxRegisters=100, got ok=%v lim=%+v", ok, lim)
	}
}

func TestCheckAuthz_404ReturnsDeniedAnd500ReturnsError(t *testing.T) {
	status := http.StatusNotFound
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Error(w, "status error", status)
	}))
	defer srv.Close()

	c := New(internalclient.NewHTTPClient(srv.URL, "x", time.Second), nil)
	ctx := context.Background()
	scopeID, userID := uuid.New(), uuid.New()

	res, err := c.CheckAuthz(ctx, scopeID, userID)
	if err != nil {
		t.Fatalf("expected nil error on 404, got %v", err)
	}
	if res == nil || res.Allowed {
		t.Fatalf("expected Allowed=false on 404, got %+v", res)
	}

	// 404 responses must not be cached; a second call hits core-iam again.
	status = http.StatusInternalServerError
	res, err = c.CheckAuthz(ctx, scopeID, userID)
	if err == nil {
		t.Fatalf("expected error on 500, got res=%+v", res)
	}
	if !internalclient.IsStatus(err, http.StatusInternalServerError) {
		t.Fatalf("expected *internalclient.StatusError with 500, got %T: %v", err, err)
	}
	if hits != 2 {
		t.Fatalf("expected 2 upstream hits (404 not cached), got %d", hits)
	}
}
