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

// The role alone decides: a plain Site Member passes the permission gate (and is stopped only by the inactive
// site here), while a request with no authz is refused.
func TestWriteRegisterAllowsSiteMember(t *testing.T) {
	s := &Service{}
	member := &internalclient.SiteAuthzResponse{Allowed: true, Role: "SITE_MEMBER", WebviewEnabled: true, IsActive: false}
	if err := s.WriteRegister(context.Background(), uuid.New(), uuid.New(), member, uuid.New(), 1, 0); !errors.Is(err, ErrSiteInactive) {
		t.Fatalf("site member: got %v, want to get past the permission gate to ErrSiteInactive", err)
	}
	if err := s.WriteRegister(context.Background(), uuid.New(), uuid.New(), nil, uuid.New(), 1, 0); !errors.Is(err, ErrWriteForbidden) {
		t.Fatalf("no authz: got %v, want ErrWriteForbidden", err)
	}
}
