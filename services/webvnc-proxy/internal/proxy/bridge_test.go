package proxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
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
	"wiredeck/services/webvnc-proxy/internal/models"
)

func TestHandleStream_SilentTargetCancelledByDrain(t *testing.T) {
	// Silent TCP listener that accepts and never sends an RFB banner
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	svc := NewService(nil, nil, nil, Config{
		IdleTimeout:   time.Minute,
		MaxSession:    5 * time.Minute,
		DevDirectDial: true,
	})

	siteID := uuid.New()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		svc.HandleStream(r.Context(), ws, &PreparedSession{
			Ticket:    Ticket{SiteID: siteID, TargetID: uuid.New(), UserID: uuid.New()},
			Target:    &models.VncTarget{ID: uuid.New(), SiteID: siteID, Name: "Silent", Host: host, Port: port},
			PlainPass: "secret",
		})
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cliWS, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cliWS.CloseNow()

	// Wait until target TCP connection is established and HandleStream is blocked inside RFB handshake
	select {
	case c := <-accepted:
		defer c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("target did not receive connection")
	}

	// DrainSite must see the in-flight handshake session and abort it immediately
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer drainCancel()
	svc.DrainSite(drainCtx, siteID, "site_drained")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HandleStream did not return after DrainSite")
	}
}

func TestHandleStream_IdleTimeoutIgnoresTargetScreenTraffic(t *testing.T) {
	// Target continuously writes framebuffer bytes while browser sends nothing.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if _, err := c.Write([]byte("RFB 003.008\n")); err != nil {
			return
		}
		tick := time.NewTicker(15 * time.Millisecond)
		defer tick.Stop()
		for range tick.C {
			if _, err := c.Write([]byte("framebuffer-update")); err != nil {
				return
			}
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	svc := NewService(nil, nil, nil, Config{
		IdleTimeout:   120 * time.Millisecond,
		MaxSession:    5 * time.Second,
		DevDirectDial: true,
	})

	siteID := uuid.New()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		svc.HandleStream(r.Context(), ws, &PreparedSession{
			Ticket: Ticket{SiteID: siteID, TargetID: uuid.New(), UserID: uuid.New()},
			Target: &models.VncTarget{ID: uuid.New(), SiteID: siteID, Name: "LiveHMI", Host: host, Port: port},
		})
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cliWS, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cliWS.CloseNow()

	// Drain incoming frames on client so target->browser writes don't block, but send ZERO browser input frames.
	go func() {
		for {
			if _, _, err := cliWS.Read(context.Background()); err != nil {
				return
			}
		}
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("idle timeout did not fire despite zero browser input")
	}
}

func TestSessionLimitsAndScopedDrains(t *testing.T) {
	svc := NewService(nil, nil, nil, Config{
		MaxSessionsPerUserPerSite: 2,
		MaxSessionsPerSite:        3,
	})
	siteID := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	target1 := uuid.New()
	target2 := uuid.New()

	mkSess := func(u, tgt uuid.UUID) (*activeSession, *string) {
		var reason string
		done := make(chan struct{})
		return &activeSession{
			siteID:   siteID,
			targetID: tgt,
			userID:   u,
			cancel: func(r string) {
				reason = r
				select {
				case <-done:
				default:
					close(done)
				}
			},
			done: done,
		}, &reason
	}

	s1, r1 := mkSess(userA, target1)
	s2, r2 := mkSess(userA, target2)
	s3, _ := mkSess(userA, target2)
	s4, r4 := mkSess(userB, target1)
	s5, _ := mkSess(userB, target2)

	if !svc.registerSession(siteID, nil, 0, uuid.New(), s1) {
		t.Fatal("session 1 should register")
	}
	if !svc.registerSession(siteID, nil, 0, uuid.New(), s2) {
		t.Fatal("session 2 should register")
	}
	if svc.registerSession(siteID, nil, 0, uuid.New(), s3) {
		t.Fatal("session 3 for userA should hit per-user-per-site cap (2)")
	}
	if !svc.registerSession(siteID, nil, 0, uuid.New(), s4) {
		t.Fatal("session 4 for userB should register (site total 3)")
	}
	if svc.registerSession(siteID, nil, 0, uuid.New(), s5) {
		t.Fatal("session 5 should hit per-site cap (3)")
	}

	// DrainTarget only cancels sessions on target1 (s1, s4)
	svc.DrainTarget(context.Background(), siteID, target1, "target_deleted")
	if *r1 != "target_deleted" || *r4 != "target_deleted" || *r2 != "" {
		t.Fatalf("unexpected DrainTarget reasons: r1=%q r2=%q r4=%q", *r1, *r2, *r4)
	}

	// DrainAll cancels remaining session s2
	svc.DrainAll(context.Background(), "proxy_shutdown")
	if *r2 != "proxy_shutdown" {
		t.Fatalf("expected proxy_shutdown on s2, got %q", *r2)
	}
}

func TestHandleStream_ViewOnlyEnforcesRFBFilterAndSurvivesExtendedClipboard(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	receivedCh := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if _, err := c.Write([]byte("RFB 003.008\n")); err != nil {
			return
		}
		all, _ := io.ReadAll(c)
		receivedCh <- all
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	svc := NewService(nil, nil, nil, Config{
		IdleTimeout:   time.Minute,
		MaxSession:    time.Minute,
		DevDirectDial: true,
	})

	siteID := uuid.New()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		svc.HandleStream(r.Context(), ws, &PreparedSession{
			Ticket: Ticket{SiteID: siteID, TargetID: uuid.New(), UserID: uuid.New(), ViewOnly: true},
			Target: &models.VncTarget{ID: uuid.New(), SiteID: siteID, Name: "ReadOnlyHMI", Host: host, Port: port, AccessMode: models.AccessModeViewOnly},
		})
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cliWS, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}

	var payload bytes.Buffer
	payload.WriteString("RFB 003.008\n")
	payload.WriteByte(1) // SecurityType None
	payload.WriteByte(0) // ClientInit non-shared (must be rewritten to shared=1)
	// KeyEvent (8B, drop)
	payload.Write([]byte{4, 1, 0, 0, 0, 0, 0, 'x'})
	// ExtendedClipboard ClientCutText caps (-16 signed length = 0xFFFFFFF0, 24B, drop)
	extCut := make([]byte, 8+16)
	extCut[0] = 6
	neg16 := int32(-16)
	binary.BigEndian.PutUint32(extCut[4:8], uint32(neg16))
	payload.Write(extCut)
	// FramebufferUpdateRequest (10B, keep)
	fbReq := []byte{3, 1, 0, 0, 0, 0, 4, 0, 3, 0}
	payload.Write(fbReq)

	if err := cliWS.Write(context.Background(), websocket.MessageBinary, payload.Bytes()); err != nil {
		t.Fatalf("ws write failed: %v", err)
	}
	_ = cliWS.Close(websocket.StatusNormalClosure, "done")

	var got []byte
	select {
	case got = <-receivedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("target did not receive filtered RFB stream")
	}

	var want bytes.Buffer
	want.WriteString("RFB 003.008\n")
	want.WriteByte(1)
	want.WriteByte(1) // shared=1 forced
	want.Write(fbReq)

	if !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("target received unexpected bytes:\ngot  %x\nwant %x", got, want.Bytes())
	}
}

// TestHandleStream_RejectsNonRFBTargetWithoutForwardingBytes verifies that a passwordless VNC target
// pointing at a non-RFB service (e.g. SSH banner or silent Modbus TCP listener) never receives client bytes.
func TestHandleStream_RejectsNonRFBTargetWithoutForwardingBytes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	received := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		// Simulate an SSH server banner instead of RFB.
		_, _ = c.Write([]byte("SSH-2.0-OpenSSH_9.6\r\n"))
		_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		b, _ := io.ReadAll(c)
		received <- b
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	svc := NewService(nil, nil, nil, Config{
		IdleTimeout:   time.Minute,
		MaxSession:    2 * time.Second,
		DevDirectDial: true,
	})

	siteID := uuid.New()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer close(done)
		svc.HandleStream(r.Context(), ws, &PreparedSession{
			Ticket: Ticket{SiteID: siteID, TargetID: uuid.New(), UserID: uuid.New()},
			Target: &models.VncTarget{ID: uuid.New(), SiteID: siteID, Name: "NotVNC", Host: host, Port: port},
		})
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	cliWS, _, err := websocket.Dial(context.Background(), wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cliWS.CloseNow()

	// Drain incoming WS frames/close handshake like a real browser while sending an attacker payload.
	go func() {
		for {
			if _, _, err := cliWS.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	_ = cliWS.Write(context.Background(), websocket.MessageBinary, []byte("RFB 003.008\nATTACKER-BYTES"))

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("HandleStream did not terminate on non-RFB target")
	}

	select {
	case got := <-received:
		if len(got) != 0 {
			t.Fatalf("expected 0 bytes forwarded to non-RFB target, got %q", string(got))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for mock target read")
	}
}

func TestRevalidateActiveSessions_DisconnectsOn404KeepsAliveOn500(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusInternalServerError)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream response", int(status.Load()))
	}))
	defer srv.Close()

	cache := sitecache.New(internalclient.NewHTTPClient(srv.URL, "tok", time.Second), nil)
	svc := NewService(nil, nil, cache, Config{IdleTimeout: time.Minute, MaxSession: time.Minute})

	siteID := uuid.New()
	portalID := uuid.New()
	userID := uuid.New()
	sessID := uuid.New()

	var cancelReason string
	svc.sessions[siteID] = map[uuid.UUID]*activeSession{
		sessID: {
			siteID:     siteID,
			scopeID:    portalID,
			portalID:   &portalID,
			userID:     userID,
			targetHost: "10.0.0.10",
			cancel:     func(reason string) { cancelReason = reason },
		},
	}

	// Transient 500 must NOT disconnect the active session.
	svc.RevalidateActiveSessions(context.Background())
	if cancelReason != "" {
		t.Fatalf("expected session to stay alive on 500, got cancelReason=%q", cancelReason)
	}

	// Deleted sub-site (404) MUST disconnect immediately with access_revoked.
	status.Store(http.StatusNotFound)
	svc.RevalidateActiveSessions(context.Background())
	if cancelReason != "access_revoked" {
		t.Fatalf("expected cancelReason=access_revoked on 404, got %q", cancelReason)
	}
}

func TestAuditRole(t *testing.T) {
	var nilAz *internalclient.SiteAuthzResponse
	if got := nilAz.AuditRole(); got != "" {
		t.Fatalf("nil authz: want empty, got %q", got)
	}
	if got := (&internalclient.SiteAuthzResponse{Role: "SITE_MEMBER"}).AuditRole(); got != "SITE_MEMBER" {
		t.Fatalf("member: want SITE_MEMBER, got %q", got)
	}
	if got := (&internalclient.SiteAuthzResponse{Role: "SITE_OPERATOR"}).AuditRole(); got != "SITE_OPERATOR" {
		t.Fatalf("operator: want SITE_OPERATOR, got %q", got)
	}
	if got := (&internalclient.SiteAuthzResponse{IsPlatformAdmin: true, Role: "SITE_MEMBER"}).AuditRole(); got != "SITE_OPERATOR" {
		t.Fatalf("platform admin: want SITE_OPERATOR, got %q", got)
	}
}
