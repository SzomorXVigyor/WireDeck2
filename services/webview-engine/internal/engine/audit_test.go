package engine

import (
	"errors"
	"fmt"
	"testing"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
)

func TestResolveWriteAuditRole(t *testing.T) {
	if got := ResolveWriteAuditRole(nil); got != "" {
		t.Fatalf("nil: want empty, got %q", got)
	}
	if got := ResolveWriteAuditRole(&internalclient.SiteAuthzResponse{Role: "SITE_MEMBER"}); got != "SITE_MEMBER" {
		t.Fatalf("member: want SITE_MEMBER, got %q", got)
	}
	if got := ResolveWriteAuditRole(&internalclient.SiteAuthzResponse{Role: "SITE_OPERATOR"}); got != "SITE_OPERATOR" {
		t.Fatalf("operator: want SITE_OPERATOR, got %q", got)
	}
	if got := ResolveWriteAuditRole(&internalclient.SiteAuthzResponse{IsPlatformAdmin: true, Role: "SITE_MEMBER"}); got != "SITE_OPERATOR" {
		t.Fatalf("platform admin: want SITE_OPERATOR, got %q", got)
	}
}

func TestExtractMappingAuditMeta(t *testing.T) {
	u, p, dt := extractMappingAuditMeta(map[string]any{
		"unit":      " C ",
		"precision": float64(2),
		"dataType":  "INT16",
	})
	if u != "C" || p != 2 || dt != "INT16" {
		t.Fatalf("unexpected meta: unit=%q precision=%d dataType=%q", u, p, dt)
	}
	u, p, dt = extractMappingAuditMeta(nil)
	if u != "" || p != 0 || dt != "" {
		t.Fatalf("nil attrs: got unit=%q precision=%d dataType=%q", u, p, dt)
	}
}

func TestSafeWriteAuditError(t *testing.T) {
	if got := safeWriteAuditError(nil); got != "" {
		t.Fatalf("nil: got %q", got)
	}
	if got := safeWriteAuditError(ErrReadOnlyMapping); got != "read-only register" {
		t.Fatalf("read-only: got %q", got)
	}
	if got := safeWriteAuditError(api.NewValidationError("value exceeds writeMax")); got != "value exceeds writeMax" {
		t.Fatalf("validation: got %q", got)
	}
	// Must never leak raw internal runner address from ErrDeviceCommunication
	commErr := fmt.Errorf("%w: dial tcp site-runner-abc:9000: connection refused", ErrDeviceCommunication)
	if got := safeWriteAuditError(commErr); got != "device communication failed" {
		t.Fatalf("comm error leaked details: got %q", got)
	}
	if got := safeWriteAuditError(errors.New("internal secret detail")); got != "write failed" {
		t.Fatalf("unknown error leaked details: got %q", got)
	}
}
