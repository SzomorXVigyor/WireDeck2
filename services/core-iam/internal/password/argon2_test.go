package password

import (
	"context"
	"errors"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	h, err := Hash("StrongPass!2026")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !Verify("StrongPass!2026", h) {
		t.Fatal("expected valid password to verify")
	}
	if Verify("WrongPass!2026", h) {
		t.Fatal("expected wrong password to fail verification")
	}
	if _, err := Hash("short"); err == nil {
		t.Fatal("expected short password to be rejected")
	}
	if err := DummyVerifyContext(context.Background(), "anything"); err != nil {
		t.Fatalf("DummyVerifyContext: %v", err)
	}

	// Verify canceled context returns ErrBusy when semaphore is saturated
	for i := 0; i < cap(hashSem); i++ {
		hashSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(hashSem); i++ {
			<-hashSem
		}
	}()
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashContext(cctx, "StrongPass!2026"); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy on saturated semaphore with canceled ctx, got %v", err)
	}
}
