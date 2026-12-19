package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
)

func TestHubRecheckAuthz_DisconnectsOn404KeepsAliveOn500(t *testing.T) {
	var status atomic.Int32
	var hits atomic.Int32
	status.Store(http.StatusInternalServerError)

	iamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "upstream response", int(status.Load()))
	}))
	defer iamSrv.Close()

	cache := sitecache.New(internalclient.NewHTTPClient(iamSrv.URL, "tok", time.Second), nil)
	hub := NewTelemetryHub(30*time.Second, nil)
	hub.recheckInterval = 20 * time.Millisecond
	NewService(nil, nil, cache, hub, nil, false)

	siteID := uuid.New()
	portalID := uuid.New()
	userID := uuid.New()
	done := make(chan struct{})

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		hub.ServeConn(r.Context(), conn, WSTicket{
			UserID:   userID,
			SiteID:   siteID,
			ScopeID:  portalID,
			PortalID: &portalID,
		})
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	cli, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.CloseNow()

	// Wait for at least two 500 recheck ticks and confirm the WebSocket is still alive.
	deadline := time.Now().Add(time.Second)
	for hits.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hits.Load() < 2 {
		t.Fatalf("expected at least 2 recheck attempts on 500, got %d", hits.Load())
	}
	if err := cli.Write(context.Background(), websocket.MessageText, []byte(`{"type":"ping"}`)); err != nil {
		t.Fatalf("expected ws to remain open on 500, write failed: %v", err)
	}
	rctx, rcancel := context.WithTimeout(context.Background(), time.Second)
	_, msg, err := cli.Read(rctx)
	rcancel()
	if err != nil || !strings.Contains(string(msg), `"pong"`) {
		t.Fatalf("expected pong while upstream returns 500, got msg=%q err=%v", string(msg), err)
	}

	// Switch upstream to 404 (deleted sub-site); hub must disconnect the WS promptly.
	status.Store(http.StatusNotFound)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ServeConn did not disconnect after 404 revocation")
	}
	rctx2, rcancel2 := context.WithTimeout(context.Background(), time.Second)
	_, _, err = cli.Read(rctx2)
	rcancel2()
	if err == nil {
		t.Fatal("expected ws read error after 404 revocation")
	}
}

func TestHubRecheckAuthz_Direct404StatusErrorRevokesSession(t *testing.T) {
	hub := NewTelemetryHub(30*time.Second, nil)
	hub.recheckInterval = 20 * time.Millisecond
	hub.SetAuthzRechecker(func(ctx context.Context, scopeID, userID uuid.UUID) (AuthzRecheckResult, error) {
		return AuthzRecheckResult{}, &internalclient.StatusError{
			Method:     http.MethodGet,
			Path:       "/internal/sites/" + scopeID.String() + "/authz",
			StatusCode: http.StatusNotFound,
			Body:       "site not found",
		}
	})

	done := make(chan struct{})
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		hub.ServeConn(r.Context(), conn, WSTicket{
			UserID:  uuid.New(),
			SiteID:  uuid.New(),
			ScopeID: uuid.New(),
		})
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	cli, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.CloseNow()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ServeConn did not exit after direct 404 StatusError")
	}
	rctx, rcancel := context.WithTimeout(context.Background(), time.Second)
	_, _, err = cli.Read(rctx)
	rcancel()
	if err == nil {
		t.Fatal("expected ws read error after direct 404 StatusError")
	}
}
