package service

import (
	"strings"
	"testing"
	"time"
)

func TestInviteDefaultsAndEmailBody(t *testing.T) {
	svc := NewIAMService(nil, Config{
		PublicBaseURL: "https://wiredeck.example.com/",
	}, nil, nil, nil, nil, nil, nil)

	if svc.cfg.InviteTTL != 48*time.Hour {
		t.Fatalf("expected default InviteTTL 48h, got %v", svc.cfg.InviteTTL)
	}
	if svc.cfg.InviteRetentionTTL != 168*time.Hour {
		t.Fatalf("expected default InviteRetentionTTL 168h, got %v", svc.cfg.InviteRetentionTTL)
	}

	body := svc.BuildInviteEmailBody("tok1234567890")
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
	}, nil, nil, nil, nil, nil, nil)

	if svc.cfg.InviteRetentionTTL != 48*time.Hour {
		t.Fatalf("expected InviteRetentionTTL clamped to InviteTTL (48h), got %v", svc.cfg.InviteRetentionTTL)
	}
}
