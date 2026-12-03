package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/services/core-iam/internal/models"
)

func TestInviteDefaultsAndEmailBody(t *testing.T) {
	svc := NewIAMService(nil, Config{
		PublicBaseURL: "https://wiredeck.example.com/",
	}, nil, nil, nil, nil, nil)

	if svc.cfg.InviteTTL != 48*time.Hour {
		t.Fatalf("expected default InviteTTL 48h, got %v", svc.cfg.InviteTTL)
	}
	if svc.cfg.InviteRetentionTTL != 168*time.Hour {
		t.Fatalf("expected default InviteRetentionTTL 168h, got %v", svc.cfg.InviteRetentionTTL)
	}

	body := svc.BuildInviteEmail("tok1234567890").Text()
	if !strings.Contains(body, "https://wiredeck.example.com/accept-invite?token=tok1234567890") {
		t.Fatalf("expected invite link in body, got:\n%s", body)
	}
	if !strings.Contains(body, "48 hours") {
		t.Fatalf("expected 48 hours expiry notice in body, got:\n%s", body)
	}
	if !strings.Contains(body, "168 hours") {
		t.Fatalf("expected 168 hours auto-deletion notice in body, got:\n%s", body)
	}
}

func TestInviteRetentionClampedToInviteTTL(t *testing.T) {
	svc := NewIAMService(nil, Config{
		InviteTTL:          48 * time.Hour,
		InviteRetentionTTL: 12 * time.Hour,
	}, nil, nil, nil, nil, nil)

	if svc.cfg.InviteRetentionTTL != 48*time.Hour {
		t.Fatalf("expected InviteRetentionTTL clamped to InviteTTL (48h), got %v", svc.cfg.InviteRetentionTTL)
	}
}

func TestLegalConfigSanitization(t *testing.T) {
	svc := NewIAMService(nil, Config{
		PrivacyPolicyURL:  " https://cdn.example.com/privacy.txt ",
		TermsOfServiceURL: "javascript:alert(1)",
	}, nil, nil, nil, nil, nil)

	lc := svc.LegalConfig()
	if lc.PrivacyPolicyURL != "https://cdn.example.com/privacy.txt" {
		t.Fatalf("expected valid https URL, got %q", lc.PrivacyPolicyURL)
	}
	if lc.TermsOfServiceURL != "" {
		t.Fatalf("expected invalid scheme stripped to empty, got %q", lc.TermsOfServiceURL)
	}
	if !svc.RequiresLegalAcceptance() {
		t.Fatal("expected RequiresLegalAcceptance() == true when at least one legal URL is configured")
	}

	emptySvc := NewIAMService(nil, Config{}, nil, nil, nil, nil, nil)
	if emptySvc.RequiresLegalAcceptance() {
		t.Fatal("expected RequiresLegalAcceptance() == false when no legal URLs are configured")
	}
}

func TestValidateInitialMemberships(t *testing.T) {
	siteA := uuid.New()
	siteB := uuid.New()

	// Platform Admins may not have explicit site memberships
	if err := validateInitialMemberships(true, nil); err != nil {
		t.Fatalf("expected nil error for platform admin with no memberships, got %v", err)
	}
	if err := validateInitialMemberships(true, []InitialMembership{{SiteID: siteA, Role: models.RoleSiteOperator}}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for platform admin with memberships, got %v", err)
	}

	// Standard users can be invited with 0, 1, or multiple distinct sites (SITE_OPERATOR or SITE_MEMBER)
	if err := validateInitialMemberships(false, nil); err != nil {
		t.Fatalf("expected nil error for standard user with no memberships, got %v", err)
	}
	if err := validateInitialMemberships(false, []InitialMembership{
		{SiteID: siteA, Role: models.RoleSiteOperator},
		{SiteID: siteB, Role: models.RoleSiteMember},
	}); err != nil {
		t.Fatalf("expected nil error for valid multi-site memberships, got %v", err)
	}

	// Duplicate site IDs are rejected
	if err := validateInitialMemberships(false, []InitialMembership{
		{SiteID: siteA, Role: models.RoleSiteOperator},
		{SiteID: siteA, Role: models.RoleSiteMember},
	}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for duplicate siteId, got %v", err)
	}

	// Invalid role or nil site ID are rejected
	if err := validateInitialMemberships(false, []InitialMembership{{SiteID: siteA, Role: "PLATFORM_ADMIN"}}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for invalid role, got %v", err)
	}
	if err := validateInitialMemberships(false, []InitialMembership{{SiteID: uuid.Nil, Role: models.RoleSiteMember}}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for nil siteId, got %v", err)
	}
}

func TestCreateInvitedUserValidationBeforeDB(t *testing.T) {
	svc := NewIAMService(nil, Config{}, nil, nil, nil, nil, nil)
	siteID := uuid.New()

	if _, _, err := svc.CreateInvitedUser(context.Background(), "admin@example.com", true, []InitialMembership{
		{SiteID: siteID, Role: models.RoleSiteOperator},
	}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error when inviting platform admin with site roles, got %v", err)
	}

	if _, _, err := svc.CreateInvitedUser(context.Background(), "user@example.com", false, []InitialMembership{
		{SiteID: siteID, Role: models.RoleSiteMember},
		{SiteID: siteID, Role: models.RoleSiteOperator},
	}); !api.IsValidationError(err) {
		t.Fatalf("expected validation error for duplicate site assignments, got %v", err)
	}
}
