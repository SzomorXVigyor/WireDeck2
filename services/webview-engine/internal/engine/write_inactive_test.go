package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
)

// Writes to an inactive site are refused before any DB or tunnel I/O (the zero Service has neither).
func TestWriteRegisterRefusesInactiveSite(t *testing.T) {
	s := &Service{}
	az := &internalclient.SiteAuthzResponse{Allowed: true, Role: "SITE_OPERATOR", WebviewEnabled: true, IsActive: false}
	err := s.WriteRegister(context.Background(), uuid.New(), uuid.New(), az, uuid.New(), 1, 0)
	if !errors.Is(err, ErrSiteInactive) || !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want ErrSiteInactive (a 409 ErrConflict)", err)
	}
}
