package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"wiredeck/services/webview-engine/internal/engine"
)

// An empty or malformed endpoints-changed body must be rejected before reaching the service, which would
// otherwise read it as "no allowed endpoints" and unlink every resource of the portal.
func TestEndpointsChangedRejectsBadBody(t *testing.T) {
	h := NewInternalRouter(nil, "tok", nil) // nil service: reaching it would panic
	for _, body := range []string{"", "{", "not json"} {
		req := httptest.NewRequest(http.MethodPost, "/internal/portals/"+uuid.NewString()+"/endpoints-changed", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: got %d, want 400", body, rec.Code)
		}
	}
}

// Deactivating a portal must only disconnect live sessions without touching DB-backed portal links.
func TestPortalDisconnectDoesNotTouchDB(t *testing.T) {
	// Zero-value Service has nil db and nil hub; DisconnectPortalSessions must be a safe no-op returning 204.
	h := NewInternalRouter(&engine.Service{}, "tok", nil)
	req := httptest.NewRequest(http.MethodPost, "/internal/portals/"+uuid.NewString()+"/disconnect", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d, want 204", rec.Code)
	}
}
