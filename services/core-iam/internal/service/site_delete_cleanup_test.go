package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
)

// Site deletion cleanup calls run in parallel, so one slow node does not add up with the others.
func TestCleanupDeletedSiteRunsCallsInParallel(t *testing.T) {
	var hits atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method %s, want DELETE", r.Method)
		}
		hits.Add(1)
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer slow.Close()
	client := internalclient.NewHTTPClient(slow.URL, "tok", 5*time.Second)

	s := &IAMService{}
	start := time.Now()
	s.cleanupDeletedSite(context.Background(), uuid.New(), []siteCleanupCall{
		{"a", client, "/runners/x"},
		{"b", client, "/internal/sites/x/data"},
		{"c", client, "/vpn-servers/x"},
		{"unset", nil, "/skipped"},
	})
	if took := time.Since(start); took > 800*time.Millisecond {
		t.Fatalf("3 calls of 300ms took %v; they should run in parallel", took)
	}
	if hits.Load() != 3 {
		t.Fatalf("%d calls made, want 3", hits.Load())
	}
}
