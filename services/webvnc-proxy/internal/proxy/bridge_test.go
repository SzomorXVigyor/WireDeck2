package proxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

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
