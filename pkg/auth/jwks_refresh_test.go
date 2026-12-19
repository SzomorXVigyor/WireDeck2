package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func mustKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// jwksServer serves whatever *current points at and counts requests.
func jwksServer(current *atomic.Pointer[JWKS], status *atomic.Int32, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if code := status.Load(); code != 0 && code != http.StatusOK {
			w.WriteHeader(int(code))
			return
		}
		_ = json.NewEncoder(w).Encode(current.Load())
	}))
}

func TestVerifierRefetchesKeyRotatedUnderSameKid(t *testing.T) {
	oldSigner := NewSignerFromKey(mustKey(t), "v1", time.Minute)
	newSigner := NewSignerFromKey(mustKey(t), "v1", time.Minute)
	var cur atomic.Pointer[JWKS]
	var status, hits atomic.Int32
	j := oldSigner.JWKS()
	cur.Store(&j)
	srv := jwksServer(&cur, &status, &hits)
	defer srv.Close()
	v := NewRemoteJWKSVerifier(srv.URL)

	tok, _, _ := oldSigner.IssueAccessToken(uuid.New(), "a@example.com", false)
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatal(err)
	}

	j2 := newSigner.JWKS()
	cur.Store(&j2)
	v.refreshMu.Lock()
	v.lastAttempt = time.Time{} // past the rate-limit window
	v.refreshMu.Unlock()
	tok2, _, _ := newSigner.IssueAccessToken(uuid.New(), "a@example.com", false)
	if _, err := v.Verify(context.Background(), tok2); err != nil {
		t.Fatalf("token signed with a key rotated under the same kid was rejected: %v", err)
	}
}

func TestVerifierDoesNotStampedeWhenJWKSDown(t *testing.T) {
	signer := NewSignerFromKey(mustKey(t), "unknown-kid", time.Minute)
	var cur atomic.Pointer[JWKS]
	var status, hits atomic.Int32
	status.Store(http.StatusServiceUnavailable)
	srv := jwksServer(&cur, &status, &hits)
	defer srv.Close()
	v := NewRemoteJWKSVerifier(srv.URL)

	tok, _, _ := signer.IssueAccessToken(uuid.New(), "a@example.com", false)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := v.Verify(context.Background(), tok); err == nil {
				t.Error("verified a token while JWKS was down")
			}
		}()
	}
	wg.Wait()
	if n := hits.Load(); n != 1 {
		t.Fatalf("JWKS fetched %d times for 50 concurrent misses, want 1", n)
	}
}

func TestVerifierKeepsKeysOnEmptyJWKS(t *testing.T) {
	signer := NewSignerFromKey(mustKey(t), "v1", time.Minute)
	other := NewSignerFromKey(mustKey(t), "other", time.Minute)
	var cur atomic.Pointer[JWKS]
	var status, hits atomic.Int32
	j := signer.JWKS()
	cur.Store(&j)
	srv := jwksServer(&cur, &status, &hits)
	defer srv.Close()
	v := NewRemoteJWKSVerifier(srv.URL)

	tok, _, _ := signer.IssueAccessToken(uuid.New(), "a@example.com", false)
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	cur.Store(&JWKS{})
	v.refreshMu.Lock()
	v.lastAttempt = time.Time{}
	v.refreshMu.Unlock()
	unknown, _, _ := other.IssueAccessToken(uuid.New(), "a@example.com", false)
	_, _ = v.Verify(context.Background(), unknown) // triggers a fetch that returns an empty set
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatalf("an empty JWKS response wiped the cached key: %v", err)
	}
}

func TestVerifierCancelledRequestDoesNotBlockJWKSRefresh(t *testing.T) {
	signer := NewSignerFromKey(mustKey(t), "v2", time.Minute)
	var cur atomic.Pointer[JWKS]
	var status, hits atomic.Int32
	j := signer.JWKS()
	cur.Store(&j)
	srv := jwksServer(&cur, &status, &hits)
	defer srv.Close()
	v := NewRemoteJWKSVerifier(srv.URL)

	tok, _, _ := signer.IssueAccessToken(uuid.New(), "a@example.com", false)

	// A cancelled caller context must not abort the shared JWKS fetch and poison the 5s cooldown.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v.Verify(cancelledCtx, tok); err != nil {
		t.Fatalf("expected detached JWKS refresh to succeed despite cancelled caller ctx, got: %v", err)
	}
	if _, err := v.Verify(context.Background(), tok); err != nil {
		t.Fatalf("follow-up request failed after cancelled caller triggered JWKS refresh: %v", err)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("expected 1 JWKS fetch, got %d", n)
	}
}
