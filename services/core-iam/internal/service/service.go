package service

import (
	"errors"
	"net/mail"
	"net/netip"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"wiredeck/pkg/auth"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/mailgopher"
	"wiredeck/pkg/valkey"
)

var (
	ErrNotFound                = errors.New("not found")
	ErrConflict                = errors.New("conflict")
	ErrInvalidCredential       = errors.New("invalid email or password")
	ErrInvalidCurrentPassword  = errors.New("current password is incorrect")
	ErrLegalAcceptanceRequired = errors.New("you must accept the legal documents to activate your account")
	ErrInvalidToken            = errors.New("invalid or expired token")
	ErrForbidden               = errors.New("forbidden")
	ErrUserDisabled            = errors.New("account is disabled or not activated")
	ErrTooManyRequests         = errors.New("too many concurrent authentication requests, please retry")
	ErrLimitExceeded           = errors.New("site resource limit exceeded")
	// ErrRouterUnavailable: a site router could not be reached over the VPN (tunnel down, node
	// unreachable, router not answering). Always wrapped with a message that is safe to show.
	ErrRouterUnavailable = errors.New("router unavailable")
)

type Config struct {
	PublicBaseURL       string
	RefreshTTL          time.Duration
	InviteTTL           time.Duration
	InviteRetentionTTL  time.Duration
	ResetTTL            time.Duration
	ReservedCIDRs       []netip.Prefix
	SkipDNSCheck        bool
	InitAdminEmail      string
	InitAdminPass       string
	PrivacyPolicyURL    string
	TermsOfServiceURL   string
	LegalDocsInlineView bool
	SupportEmail        string
	AppEnv              string
	InternalAPIToken    string
}

type PublicConfig struct {
	SupportEmail string `json:"supportEmail,omitempty"`
	Environment  string `json:"environment"`
}

type IAMService struct {
	db       *bun.DB
	vk       *valkey.Client
	cfg      Config
	signer   *auth.Signer
	wgCipher *wcrypto.Cipher
	mailer   *mailgopher.Client
	webview  *internalclient.HTTPClient
	webvnc   *internalclient.HTTPClient
}

func NewIAMService(
	db *bun.DB,
	cfg Config,
	signer *auth.Signer,
	wgCipher *wcrypto.Cipher,
	mailer *mailgopher.Client,
	webview *internalclient.HTTPClient,
	webvnc *internalclient.HTTPClient,
) *IAMService {
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 30 * 24 * time.Hour
	}
	if cfg.InviteTTL <= 0 {
		cfg.InviteTTL = 48 * time.Hour
	}
	if cfg.InviteRetentionTTL <= 0 {
		cfg.InviteRetentionTTL = 168 * time.Hour
	}
	if cfg.InviteRetentionTTL < cfg.InviteTTL {
		cfg.InviteRetentionTTL = cfg.InviteTTL
	}
	if cfg.ResetTTL <= 0 {
		cfg.ResetTTL = time.Hour
	}
	cfg.PrivacyPolicyURL = sanitizeExternalURL(cfg.PrivacyPolicyURL)
	cfg.TermsOfServiceURL = sanitizeExternalURL(cfg.TermsOfServiceURL)
	cfg.SupportEmail = sanitizeSupportEmail(cfg.SupportEmail)
	cfg.AppEnv = sanitizeAppEnv(cfg.AppEnv)
	return &IAMService{
		db:       db,
		cfg:      cfg,
		signer:   signer,
		wgCipher: wgCipher,
		mailer:   mailer,
		webview:  webview,
		webvnc:   webvnc,
	}
}

func (s *IAMService) Signer() *auth.Signer { return s.signer }

// PublicConfig returns public UI configuration such as support email and runtime environment.
func (s *IAMService) PublicConfig() PublicConfig {
	return PublicConfig{
		SupportEmail: s.cfg.SupportEmail,
		Environment:  sanitizeAppEnv(s.cfg.AppEnv),
	}
}

func sanitizeAppEnv(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || len(trimmed) > 32 {
		return "production"
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return "production"
		}
	}
	return trimmed
}

func sanitizeSupportEmail(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 254 || strings.ContainsAny(trimmed, "\r\n\t ") {
		return ""
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return ""
	}
	at := strings.LastIndexByte(addr.Address, '@')
	if at <= 0 || at >= len(addr.Address)-1 {
		return ""
	}
	return addr.Address
}

// SetValkey attaches the shared Valkey runtime/cache client to IAMService.
func (s *IAMService) SetValkey(vk *valkey.Client) { s.vk = vk }
