package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/mailgopher"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/password"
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

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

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
	InternalAPIToken    string
}

type PublicConfig struct {
	SupportEmail string `json:"supportEmail,omitempty"`
}

type LegalConfig struct {
	PrivacyPolicyURL  string `json:"privacyPolicyUrl,omitempty"`
	TermsOfServiceURL string `json:"termsOfServiceUrl,omitempty"`
	InlineView        bool   `json:"inlineView,omitempty"`
}

type LegalDocument struct {
	Doc         string    `json:"doc"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	ContentType string    `json:"contentType"`
	SourceURL   string    `json:"sourceUrl"`
	FetchedAt   time.Time `json:"fetchedAt"`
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

// PublicConfig returns public UI configuration such as the configured support email address.
func (s *IAMService) PublicConfig() PublicConfig {
	return PublicConfig{
		SupportEmail: s.cfg.SupportEmail,
	}
}

// LegalConfig returns the configured external legal document URLs (empty strings if unset).
func (s *IAMService) LegalConfig() LegalConfig {
	return LegalConfig{
		PrivacyPolicyURL:  s.cfg.PrivacyPolicyURL,
		TermsOfServiceURL: s.cfg.TermsOfServiceURL,
		InlineView:        s.cfg.LegalDocsInlineView && s.RequiresLegalAcceptance(),
	}
}

// RequiresLegalAcceptance reports whether at least one legal document URL is configured.
func (s *IAMService) RequiresLegalAcceptance() bool {
	return s.cfg.PrivacyPolicyURL != "" || s.cfg.TermsOfServiceURL != ""
}

const maxLegalDocBytes = 1 << 20 // 1 MiB safety cap

// FetchLegalDocument downloads the configured remote legal document ("privacy" or "terms")
// for same-domain styled rendering when LegalDocsInlineView is enabled.
func (s *IAMService) FetchLegalDocument(ctx context.Context, doc string) (*LegalDocument, error) {
	if !s.cfg.LegalDocsInlineView {
		return nil, ErrNotFound
	}
	var targetURL, title string
	switch doc {
	case "privacy":
		targetURL = s.cfg.PrivacyPolicyURL
		title = "Privacy Policy"
	case "terms":
		targetURL = s.cfg.TermsOfServiceURL
		title = "Terms of Service"
	default:
		return nil, ErrNotFound
	}
	if targetURL == "" {
		return nil, ErrNotFound
	}

	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[LegalDocument](ctx, s.vk, valkey.KeyLegalDocCache(doc)); err == nil && ok && cached.SourceURL == targetURL {
			return &cached, nil
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build legal document request: %w", err)
	}
	req.Header.Set("Accept", "text/plain, text/markdown, text/*;q=0.9, */*;q=0.5")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch legal document: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote legal document returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxLegalDocBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read legal document body: %w", err)
	}
	if len(raw) > maxLegalDocBytes {
		return nil, fmt.Errorf("remote legal document exceeds maximum allowed size (%d bytes)", maxLegalDocBytes)
	}

	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if ct == "" {
		ct = "text/plain; charset=utf-8"
	}

	out := &LegalDocument{
		Doc:         doc,
		Title:       title,
		Content:     strings.ReplaceAll(string(raw), "\r\n", "\n"),
		ContentType: ct,
		SourceURL:   targetURL,
		FetchedAt:   time.Now().UTC(),
	}
	if s.vk != nil {
		_ = s.vk.SetJSON(ctx, valkey.KeyLegalDocCache(doc), out, valkey.TTLLegalDocCache)
	}
	return out, nil
}

func sanitizeExternalURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return u.String()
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

func (s *IAMService) hydrateSitesRuntime(ctx context.Context, sites []*models.Site) {
	if len(sites) == 0 {
		return
	}
	var rtByKey map[string]valkey.RunnerRuntime
	if s.vk != nil {
		keys := make([]string, len(sites))
		for i, site := range sites {
			keys[i] = valkey.KeyRunnerRuntime(site.ID)
		}
		if res, err := valkey.MGetJSON[valkey.RunnerRuntime](ctx, s.vk, keys); err == nil {
			rtByKey = res
		} else {
			slog.Warn("valkey_mget_site_runtime_failed", "error", err)
		}
	}
	for _, site := range sites {
		if !site.IsActive {
			site.Status = "OFFLINE"
			site.HandshakeState = "UNSPECIFIED"
			site.LastHandshakeAt = nil
			continue
		}
		if rt, ok := rtByKey[valkey.KeyRunnerRuntime(site.ID)]; ok {
			if rt.Status != "" {
				site.Status = rt.Status
			} else {
				site.Status = "UNKNOWN"
			}
			if rt.HandshakeState != "" {
				site.HandshakeState = rt.HandshakeState
			} else {
				site.HandshakeState = "UNSPECIFIED"
			}
			site.LastHandshakeAt = rt.LastHandshakeAt
		} else {
			site.Status = "UNKNOWN"
			site.HandshakeState = "UNSPECIFIED"
			site.LastHandshakeAt = nil
		}
	}
}

func (s *IAMService) hydrateSiteRuntime(ctx context.Context, site *models.Site) {
	if site == nil {
		return
	}
	s.hydrateSitesRuntime(ctx, []*models.Site{site})
}

func (s *IAMService) childPortalIDs(ctx context.Context, siteID uuid.UUID) []uuid.UUID {
	if s.db == nil {
		return nil
	}
	var ids []uuid.UUID
	_ = s.db.NewSelect().
		Table("site_portals").
		Column("id").
		Where("site_id = ?", siteID).
		Scan(ctx, &ids)
	return ids
}

func (s *IAMService) invalidateSiteCache(ctx context.Context, siteID uuid.UUID, extraPortalIDs ...uuid.UUID) {
	if s.vk == nil {
		return
	}
	_ = s.vk.Del(ctx, valkey.KeySitesRuntime())
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzSite(siteID))
	seen := make(map[uuid.UUID]struct{})
	for _, pid := range append(s.childPortalIDs(ctx, siteID), extraPortalIDs...) {
		if pid == uuid.Nil {
			continue
		}
		if _, dup := seen[pid]; !dup {
			seen[pid] = struct{}{}
			_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzPortal(pid))
		}
	}
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixUserSitesAll())
}

func (s *IAMService) invalidateMembershipCache(ctx context.Context, siteID, userID uuid.UUID) {
	if s.vk == nil {
		return
	}
	keys := []string{valkey.KeyAuthz(siteID, userID), valkey.KeyUserSites(userID)}
	for _, pid := range s.childPortalIDs(ctx, siteID) {
		keys = append(keys, valkey.KeyAuthz(pid, userID))
	}
	_ = s.vk.Del(ctx, keys...)
}

func (s *IAMService) invalidateUserCache(ctx context.Context, userID uuid.UUID) {
	if s.vk == nil {
		return
	}
	_ = s.vk.Del(ctx, valkey.KeyUserSites(userID), valkey.KeyUserState(userID))
	_ = s.vk.DelByPrefix(ctx, valkey.PrefixAuthzAll())
}

// ResolveLiveUserState returns the user's current status and platform-admin flag,
// backed by a short-lived Valkey cache invalidated on every UpdateUser/DeleteUser.
// Returns (nil, nil) only when s.db is nil (router-level unit tests without DB).
func (s *IAMService) ResolveLiveUserState(ctx context.Context, userID uuid.UUID) (*valkey.CachedUserState, error) {
	if s.db == nil {
		return nil, nil
	}
	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[valkey.CachedUserState](ctx, s.vk, valkey.KeyUserState(userID)); err == nil && ok {
			return &cached, nil
		}
	}
	var row struct {
		Status          string `bun:"status"`
		IsPlatformAdmin bool   `bun:"is_platform_admin"`
	}
	if err := s.db.NewSelect().
		Table("users").
		Column("status", "is_platform_admin").
		Where("id = ?", userID).
		Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	state := &valkey.CachedUserState{
		Status:          row.Status,
		IsPlatformAdmin: row.IsPlatformAdmin,
	}
	if s.vk != nil {
		_ = s.vk.SetJSON(ctx, valkey.KeyUserState(userID), state, valkey.TTLUserStateCache)
	}
	return state, nil
}

// VerifyPlatformAdminDB performs an uncached primary-key lookup to guarantee that
// demoted, disabled, or deleted platform admins lose admin privileges immediately.
func (s *IAMService) VerifyPlatformAdminDB(ctx context.Context, userID uuid.UUID) error {
	if s.db == nil {
		return nil
	}
	var row struct {
		Status          string `bun:"status"`
		IsPlatformAdmin bool   `bun:"is_platform_admin"`
	}
	if err := s.db.NewSelect().
		Table("users").
		Column("status", "is_platform_admin").
		Where("id = ?", userID).
		Scan(ctx, &row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		return err
	}
	if row.Status != models.UserStatusActive || !row.IsPlatformAdmin {
		return ErrForbidden
	}
	return nil
}

// BootstrapAdmin creates the initial platform admin idempotently if zero platform admins exist.
func (s *IAMService) BootstrapAdmin(ctx context.Context) error {
	if strings.TrimSpace(s.cfg.InitAdminEmail) == "" || strings.TrimSpace(s.cfg.InitAdminPass) == "" {
		return nil
	}
	count, err := s.db.NewSelect().Model((*models.User)(nil)).
		Where("is_platform_admin = TRUE").
		Count(ctx)
	if err != nil {
		return fmt.Errorf("check bootstrap admin: %w", err)
	}
	if count > 0 {
		return nil
	}
	hash, err := password.Hash(s.cfg.InitAdminPass)
	if err != nil {
		return fmt.Errorf("hash bootstrap admin password: %w", err)
	}
	u := &models.User{
		Email:           strings.ToLower(strings.TrimSpace(s.cfg.InitAdminEmail)),
		PasswordHash:    &hash,
		Status:          models.UserStatusActive,
		IsPlatformAdmin: true,
	}
	if _, err := s.db.NewInsert().Model(u).Exec(ctx); err != nil {
		return fmt.Errorf("insert bootstrap admin: %w", err)
	}
	slog.Info("bootstrap_platform_admin_created", "email", u.Email, "user_id", u.ID)
	return nil
}

// Auth flows

type AuthResult struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
	User             models.User
}

func (s *IAMService) Login(ctx context.Context, email, plainPassword string) (*AuthResult, error) {
	u := new(models.User)
	err := s.db.NewSelect().Model(u).Where("email = ?", strings.ToLower(strings.TrimSpace(email))).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if derr := password.DummyVerifyContext(ctx, plainPassword); errors.Is(derr, password.ErrBusy) {
				return nil, ErrTooManyRequests
			}
			return nil, ErrInvalidCredential
		}
		return nil, err
	}
	if u.Status != models.UserStatusActive || u.PasswordHash == nil {
		if derr := password.DummyVerifyContext(ctx, plainPassword); errors.Is(derr, password.ErrBusy) {
			return nil, ErrTooManyRequests
		}
		return nil, ErrInvalidCredential
	}
	ok, verr := password.VerifyContext(ctx, plainPassword, *u.PasswordHash)
	if errors.Is(verr, password.ErrBusy) {
		return nil, ErrTooManyRequests
	}
	if verr != nil || !ok {
		return nil, ErrInvalidCredential
	}
	return s.issueSession(ctx, *u)
}

var errRefreshAlreadyRotated = errors.New("refresh token already rotated")

// revokeRefreshChainOnReuse revokes every live refresh token of the user after an already-rotated token was
// presented again (replay or a concurrent duplicate), forcing a fresh login.
func (s *IAMService) revokeRefreshChainOnReuse(ctx context.Context, rt *models.RefreshToken) {
	slog.Warn("refresh_token_reuse_detected", "user_id", rt.UserID, "token_id", rt.ID)
	if _, err := s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
		Set("revoked_at = ?", time.Now().UTC()).
		Where("user_id = ? AND revoked_at IS NULL", rt.UserID).
		Exec(ctx); err != nil {
		slog.Error("refresh_token_reuse_revoke_failed", "user_id", rt.UserID, "error", err)
	}
}

func (s *IAMService) Refresh(ctx context.Context, rawRefresh string) (*AuthResult, error) {
	if rawRefresh == "" {
		return nil, ErrInvalidToken
	}
	hash := wcrypto.HashToken(rawRefresh)
	rt := new(models.RefreshToken)
	err := s.db.NewSelect().Model(rt).Where("token_hash = ?", hash).Scan(ctx)
	if err != nil {
		return nil, ErrInvalidToken
	}

	now := time.Now().UTC()
	// Reuse of an already-rotated or revoked refresh token revokes the entire user chain.
	if rt.RevokedAt != nil || rt.ReplacedByID != nil {
		s.revokeRefreshChainOnReuse(ctx, rt)
		return nil, ErrInvalidToken
	}
	if now.After(rt.ExpiresAt) {
		return nil, ErrInvalidToken
	}

	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", rt.UserID).Scan(ctx); err != nil {
		return nil, ErrInvalidToken
	}
	if u.Status != models.UserStatusActive {
		return nil, ErrUserDisabled
	}

	rawNew, newHash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return nil, err
	}
	newRT := &models.RefreshToken{
		ID:        uuid.New(),
		UserID:    u.ID,
		TokenHash: newHash,
		ExpiresAt: now.Add(s.cfg.RefreshTTL),
	}

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(newRT).Exec(ctx); err != nil {
			return err
		}
		// The guard makes rotation single-use: a concurrent refresh with the same token blocks on the row lock,
		// re-evaluates the WHERE after the winner commits, matches nothing, and rolls back its own insert.
		res, err := tx.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", now).
			Set("replaced_by_id = ?", newRT.ID).
			Where("id = ? AND revoked_at IS NULL AND replaced_by_id IS NULL", rt.ID).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return errRefreshAlreadyRotated
		}
		return nil
	})
	if errors.Is(err, errRefreshAlreadyRotated) {
		// The SPA serializes refreshes across tabs (Web Locks), so a concurrent duplicate is treated as reuse.
		s.revokeRefreshChainOnReuse(ctx, rt)
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	accessTok, accessExp, err := s.signer.IssueAccessToken(u.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken:      accessTok,
		AccessExpiresAt:  accessExp,
		RefreshToken:     rawNew,
		RefreshExpiresAt: newRT.ExpiresAt,
		User:             *u,
	}, nil
}

func (s *IAMService) Logout(ctx context.Context, rawRefresh string) error {
	if rawRefresh == "" {
		return nil
	}
	now := time.Now().UTC()
	_, err := s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
		Set("revoked_at = ?", now).
		Where("token_hash = ? AND revoked_at IS NULL", wcrypto.HashToken(rawRefresh)).
		Exec(ctx)
	return err
}

func (s *IAMService) issueSession(ctx context.Context, u models.User) (*AuthResult, error) {
	accessTok, accessExp, err := s.signer.IssueAccessToken(u.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return nil, err
	}
	rawRefresh, refreshHash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return nil, err
	}
	rt := &models.RefreshToken{
		ID:        uuid.New(),
		UserID:    u.ID,
		TokenHash: refreshHash,
		ExpiresAt: time.Now().UTC().Add(s.cfg.RefreshTTL),
	}
	if _, err := s.db.NewInsert().Model(rt).Exec(ctx); err != nil {
		return nil, err
	}
	return &AuthResult{
		AccessToken:      accessTok,
		AccessExpiresAt:  accessExp,
		RefreshToken:     rawRefresh,
		RefreshExpiresAt: rt.ExpiresAt,
		User:             u,
	}, nil
}

// Invite and password flows

type TokenCheckResult struct {
	Valid  bool
	Reason string // "", "INVALID", "EXPIRED", "USED"
	Email  string
}

func (s *IAMService) VerifyUserToken(ctx context.Context, rawToken, tokenType string) TokenCheckResult {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" || s.db == nil {
		return TokenCheckResult{Valid: false, Reason: "INVALID"}
	}
	ut := new(models.UserToken)
	err := s.db.NewSelect().Model(ut).
		Where("token_hash = ? AND type = ?", wcrypto.HashToken(trimmed), tokenType).
		Scan(ctx)
	if err != nil {
		return TokenCheckResult{Valid: false, Reason: "INVALID"}
	}
	if ut.UsedAt != nil {
		return TokenCheckResult{Valid: false, Reason: "USED"}
	}
	if time.Now().UTC().After(ut.ExpiresAt) {
		return TokenCheckResult{Valid: false, Reason: "EXPIRED"}
	}
	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", ut.UserID).Scan(ctx); err != nil {
		return TokenCheckResult{Valid: false, Reason: "INVALID"}
	}
	if u.Status == models.UserStatusDisabled {
		return TokenCheckResult{Valid: false, Reason: "INVALID"}
	}
	if tokenType == models.TokenTypeInvite && u.Status == models.UserStatusActive {
		return TokenCheckResult{Valid: false, Reason: "USED"}
	}
	res := TokenCheckResult{Valid: true}
	if tokenType == models.TokenTypeInvite {
		res.Email = u.Email
	}
	return res
}

func (s *IAMService) AcceptInvite(ctx context.Context, rawToken, newPassword string, acceptedLegal bool) error {
	if s.RequiresLegalAcceptance() && !acceptedLegal {
		return ErrLegalAcceptanceRequired
	}
	if len(newPassword) < 8 {
		return api.NewValidationError("password must be at least 8 characters")
	}
	ut := new(models.UserToken)
	err := s.db.NewSelect().Model(ut).
		Where("token_hash = ? AND type = ? AND used_at IS NULL", wcrypto.HashToken(strings.TrimSpace(rawToken)), models.TokenTypeInvite).
		Scan(ctx)
	if err != nil || time.Now().UTC().After(ut.ExpiresAt) {
		return ErrInvalidToken
	}
	hash, err := password.HashContext(ctx, newPassword)
	if err != nil {
		if errors.Is(err, password.ErrBusy) {
			return ErrTooManyRequests
		}
		return err
	}

	now := time.Now().UTC()
	u := new(models.User)
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(u).Where("id = ?", ut.UserID).Scan(ctx); err != nil {
			return err
		}
		if u.Status == models.UserStatusDisabled {
			return ErrUserDisabled
		}
		if u.Status == models.UserStatusActive {
			return ErrInvalidToken
		}
		u.PasswordHash = &hash
		u.Status = models.UserStatusActive
		u.UpdatedAt = now
		if _, err := tx.NewUpdate().Model(u).Column("password_hash", "status", "updated_at").WherePK().Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().Model((*models.UserToken)(nil)).
			Set("used_at = ?", now).
			Where("user_id = ? AND type = ? AND used_at IS NULL", u.ID, models.TokenTypeInvite).
			Exec(ctx)
		return err
	})
}

func (s *IAMService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", userID).Scan(ctx); err != nil {
		return ErrNotFound
	}
	if u.Status != models.UserStatusActive || u.PasswordHash == nil {
		return ErrUserDisabled
	}
	ok, verr := password.VerifyContext(ctx, currentPassword, *u.PasswordHash)
	if errors.Is(verr, password.ErrBusy) {
		return ErrTooManyRequests
	}
	if verr != nil || !ok {
		return ErrInvalidCurrentPassword
	}
	newHash, err := password.HashContext(ctx, newPassword)
	if err != nil {
		if errors.Is(err, password.ErrBusy) {
			return ErrTooManyRequests
		}
		return err
	}
	now := time.Now().UTC()
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		u.PasswordHash = &newHash
		u.UpdatedAt = now
		if _, err := tx.NewUpdate().Model(u).Column("password_hash", "updated_at").WherePK().Exec(ctx); err != nil {
			return err
		}
		// Revoke all existing refresh sessions on password change
		_, err := tx.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", now).
			Where("user_id = ? AND revoked_at IS NULL", u.ID).
			Exec(ctx)
		return err
	})
}

// passwordResetSlots caps concurrent background reset sends; requests beyond it are dropped (and logged).
var passwordResetSlots = make(chan struct{}, 8)

// RequestPasswordReset returns at once and does the lookup, token insert and mail on a detached goroutine, so the
// response time is the same whether or not the email belongs to an active user (anti-enumeration).
func (s *IAMService) RequestPasswordReset(ctx context.Context, email string) {
	select {
	case passwordResetSlots <- struct{}{}:
	default:
		slog.Warn("password_reset_dropped_busy")
		return
	}
	go func() {
		defer func() { <-passwordResetSlots }()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		s.sendPasswordReset(ctx, email)
	}()
}

func (s *IAMService) sendPasswordReset(ctx context.Context, email string) {
	u := new(models.User)
	err := s.db.NewSelect().Model(u).
		Where("email = ? AND status = ?", strings.ToLower(strings.TrimSpace(email)), models.UserStatusActive).
		Scan(ctx)
	if err != nil {
		return // anti-enumeration
	}
	raw, hash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return
	}
	ut := &models.UserToken{
		UserID:    u.ID,
		Type:      models.TokenTypePasswordReset,
		TokenHash: hash,
		ExpiresAt: time.Now().UTC().Add(s.cfg.ResetTTL),
	}
	if _, err := s.db.NewInsert().Model(ut).Exec(ctx); err != nil {
		slog.Error("insert_password_reset_token_failed", "error", err)
		return
	}
	link := fmt.Sprintf("%s/reset-password?token=%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), raw)
	mail := mailgopher.Email{
		Subject: "WireDeck - Password Reset",
		Title:   "Reset your password",
		Body:    "A password reset was requested for your WireDeck account. Open the link below within 1 hour to set a new password.",
		Action:  "Reset password",
		URL:     link,
		Note:    "If you did not request this, you can safely ignore this email.",
	}
	if err := s.mailer.Send(ctx, []string{u.Email}, mail); err != nil {
		slog.Warn("password_reset_email_failed", "email", u.Email, "error", err)
	}
}

func (s *IAMService) ResetPassword(ctx context.Context, rawToken, newPassword string) error {
	if len(newPassword) < 8 {
		return api.NewValidationError("password must be at least 8 characters")
	}
	ut := new(models.UserToken)
	err := s.db.NewSelect().Model(ut).
		Where("token_hash = ? AND type = ? AND used_at IS NULL", wcrypto.HashToken(rawToken), models.TokenTypePasswordReset).
		Scan(ctx)
	if err != nil || time.Now().UTC().After(ut.ExpiresAt) {
		return ErrInvalidToken
	}
	newHash, err := password.HashContext(ctx, newPassword)
	if err != nil {
		if errors.Is(err, password.ErrBusy) {
			return ErrTooManyRequests
		}
		return err
	}

	now := time.Now().UTC()
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model((*models.User)(nil)).
			Set("password_hash = ?, updated_at = ?", newHash, now).
			Where("id = ?", ut.UserID).
			Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", now).
			Where("user_id = ? AND revoked_at IS NULL", ut.UserID).
			Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewUpdate().Model((*models.UserToken)(nil)).
			Set("used_at = ?", now).
			Where("user_id = ? AND type = ? AND used_at IS NULL", ut.UserID, models.TokenTypePasswordReset).
			Exec(ctx)
		return err
	})
}

// User management (Platform Admin)

type InitialMembership struct {
	SiteID uuid.UUID
	Role   string
}

// UserSiteMembershipView describes a user's explicit site or sub-site role for Platform Admin listings.
type UserSiteMembershipView struct {
	SiteID         uuid.UUID
	SiteName       string
	SiteSlug       string
	Role           string
	ScopeType      string // "SITE" | "PORTAL"
	ParentSiteID   *uuid.UUID
	ParentSiteName string
}

// AdminUserView pairs a user record with their explicit site memberships.
// Platform Administrators implicitly act as Site Operators on all sites and never hold explicit rows.
type AdminUserView struct {
	User        models.User
	Memberships []UserSiteMembershipView
}

func validateInitialMemberships(isPlatformAdmin bool, memberships []InitialMembership) error {
	if isPlatformAdmin && len(memberships) > 0 {
		return api.NewValidationError("platform administrators already have operator access to all sites and cannot be assigned site roles")
	}
	seen := make(map[uuid.UUID]struct{}, len(memberships))
	for _, m := range memberships {
		if m.SiteID == uuid.Nil {
			return api.NewValidationError("siteId is required for each membership")
		}
		if m.Role != models.RoleSiteOperator && m.Role != models.RoleSiteMember {
			return api.ValidationErrorf("invalid site role %q", m.Role)
		}
		if _, dup := seen[m.SiteID]; dup {
			return api.NewValidationError("duplicate site assignment in memberships")
		}
		seen[m.SiteID] = struct{}{}
	}
	return nil
}

func (s *IAMService) GetUser(ctx context.Context, id uuid.UUID) (*models.User, error) {
	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (s *IAMService) ListUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := s.db.NewSelect().Model(&users).Order("created_at DESC").Scan(ctx)
	return users, err
}

// ListUsersWithMemberships returns all platform users along with their assigned sites and roles.
// Platform Administrators always have an empty membership list because they implicitly have access to all sites.
// Sub-site (portal) assignments are included when the user does not already hold direct membership on the parent site.
func (s *IAMService) ListUsersWithMemberships(ctx context.Context) ([]AdminUserView, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	var allMemberships []models.SiteMembership
	if err := s.db.NewSelect().
		Model(&allMemberships).
		Relation("Site").
		Order("site.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	var allPortalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().
		Model(&allPortalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	byUser := make(map[uuid.UUID][]UserSiteMembershipView, len(users))
	directSitesByUser := make(map[uuid.UUID]map[uuid.UUID]struct{}, len(users))
	for _, m := range allMemberships {
		if m.Site == nil {
			continue
		}
		if directSitesByUser[m.UserID] == nil {
			directSitesByUser[m.UserID] = make(map[uuid.UUID]struct{})
		}
		directSitesByUser[m.UserID][m.SiteID] = struct{}{}
		byUser[m.UserID] = append(byUser[m.UserID], UserSiteMembershipView{
			SiteID:    m.SiteID,
			SiteName:  m.Site.Name,
			SiteSlug:  m.Site.Slug,
			Role:      m.Role,
			ScopeType: "SITE",
		})
	}

	for _, pm := range allPortalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		if _, hasParent := directSitesByUser[pm.UserID][pm.Portal.SiteID]; hasParent {
			continue
		}
		parentID := pm.Portal.SiteID
		byUser[pm.UserID] = append(byUser[pm.UserID], UserSiteMembershipView{
			SiteID:         pm.Portal.ID,
			SiteName:       pm.Portal.Name,
			SiteSlug:       pm.Portal.Slug,
			Role:           models.RoleSiteMember,
			ScopeType:      "PORTAL",
			ParentSiteID:   &parentID,
			ParentSiteName: pm.Portal.Site.Name,
		})
	}

	out := make([]AdminUserView, len(users))
	for i, u := range users {
		var mems []UserSiteMembershipView
		if !u.IsPlatformAdmin {
			mems = byUser[u.ID]
		}
		if mems == nil {
			mems = []UserSiteMembershipView{}
		}
		out[i] = AdminUserView{
			User:        u,
			Memberships: mems,
		}
	}
	return out, nil
}

// GetUserMemberships returns the explicit site and sub-site memberships for a non-admin user.
// Sub-site memberships are included only when the user does not already have direct access on the parent site.
func (s *IAMService) GetUserMemberships(ctx context.Context, userID uuid.UUID, isPlatformAdmin bool) ([]UserSiteMembershipView, error) {
	if isPlatformAdmin {
		return []UserSiteMembershipView{}, nil
	}
	var memberships []models.SiteMembership
	if err := s.db.NewSelect().
		Model(&memberships).
		Relation("Site").
		Where("sm.user_id = ?", userID).
		Order("site.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}
	var portalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().
		Model(&portalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Where("spm.user_id = ?", userID).
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	directSites := make(map[uuid.UUID]struct{}, len(memberships))
	out := make([]UserSiteMembershipView, 0, len(memberships)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site == nil {
			continue
		}
		directSites[m.SiteID] = struct{}{}
		out = append(out, UserSiteMembershipView{
			SiteID:    m.SiteID,
			SiteName:  m.Site.Name,
			SiteSlug:  m.Site.Slug,
			Role:      m.Role,
			ScopeType: "SITE",
		})
	}
	for _, pm := range portalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		if _, hasParent := directSites[pm.Portal.SiteID]; hasParent {
			continue
		}
		parentID := pm.Portal.SiteID
		out = append(out, UserSiteMembershipView{
			SiteID:         pm.Portal.ID,
			SiteName:       pm.Portal.Name,
			SiteSlug:       pm.Portal.Slug,
			Role:           models.RoleSiteMember,
			ScopeType:      "PORTAL",
			ParentSiteID:   &parentID,
			ParentSiteName: pm.Portal.Site.Name,
		})
	}
	return out, nil
}

func (s *IAMService) CreateInvitedUser(ctx context.Context, email string, isPlatformAdmin bool, memberships []InitialMembership) (*models.User, bool, error) {
	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" {
		return nil, false, api.NewValidationError("email is required")
	}
	if err := validateInitialMemberships(isPlatformAdmin, memberships); err != nil {
		return nil, false, err
	}
	raw, hash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return nil, false, err
	}

	u := &models.User{
		ID:              uuid.New(),
		Email:           normEmail,
		Status:          models.UserStatusInvited,
		IsPlatformAdmin: isPlatformAdmin,
	}

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if len(memberships) > 0 {
			siteIDs := make([]uuid.UUID, len(memberships))
			for i, m := range memberships {
				siteIDs[i] = m.SiteID
			}
			existingCount, err := tx.NewSelect().Model((*models.Site)(nil)).Where("id IN (?)", bun.List(siteIDs)).Count(ctx)
			if err != nil {
				return err
			}
			if existingCount != int64(len(siteIDs)) {
				return api.NewValidationError("one or more selected sites do not exist")
			}
		}
		if _, err := tx.NewInsert().Model(u).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		for _, m := range memberships {
			sm := &models.SiteMembership{
				UserID: u.ID,
				SiteID: m.SiteID,
				Role:   m.Role,
			}
			if _, err := tx.NewInsert().Model(sm).Exec(ctx); err != nil {
				return err
			}
		}
		ut := &models.UserToken{
			UserID:    u.ID,
			Type:      models.TokenTypeInvite,
			TokenHash: hash,
			ExpiresAt: time.Now().UTC().Add(s.cfg.InviteTTL),
		}
		_, err := tx.NewInsert().Model(ut).Exec(ctx)
		return err
	})
	if err != nil {
		return nil, false, err
	}

	sent := s.sendInviteEmail(ctx, u.Email, raw)
	return u, sent, nil
}

func (s *IAMService) ResendInvite(ctx context.Context, userID uuid.UUID) (bool, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return false, err
	}
	if u.Status != models.UserStatusInvited {
		return false, fmt.Errorf("%w: user is already %s", ErrConflict, u.Status)
	}
	raw, hash, err := wcrypto.GenerateToken(32)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	ut := &models.UserToken{
		UserID:    u.ID,
		Type:      models.TokenTypeInvite,
		TokenHash: hash,
		ExpiresAt: now.Add(s.cfg.InviteTTL),
		CreatedAt: now,
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().Model((*models.User)(nil)).
			Set("updated_at = ?", now).
			Where("id = ? AND status = ?", u.ID, models.UserStatusInvited).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: user is no longer in INVITED state", ErrConflict)
		}
		_, err = tx.NewInsert().Model(ut).Exec(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	return s.sendInviteEmail(ctx, u.Email, raw), nil
}

// BuildInviteEmail builds the invitation email including link expiry and retention policy.
func (s *IAMService) BuildInviteEmail(rawToken string) mailgopher.Email {
	link := fmt.Sprintf("%s/accept-invite?token=%s", strings.TrimRight(s.cfg.PublicBaseURL, "/"), rawToken)
	inviteHours := int(s.cfg.InviteTTL / time.Hour)
	if inviteHours <= 0 {
		inviteHours = 48
	}
	retentionHours := int(s.cfg.InviteRetentionTTL / time.Hour)
	if retentionHours <= 0 {
		retentionHours = 168
	}
	return mailgopher.Email{
		Subject: "You are invited to WireDeck",
		Title:   "Welcome to WireDeck",
		Body:    fmt.Sprintf("An administrator has created an account for you. Open the link below within %d hours to set your password and activate your account.", inviteHours),
		Action:  "Activate account",
		URL:     link,
		Note:    fmt.Sprintf("This activation link expires after %d hours. If registration is not completed or a new invitation link is not resent within %d hours, your email address and pending invitation will be automatically deleted from the system.", inviteHours, retentionHours),
	}
}

func (s *IAMService) sendInviteEmail(ctx context.Context, email, rawToken string) bool {
	if err := s.mailer.Send(ctx, []string{email}, s.BuildInviteEmail(rawToken)); err != nil {
		slog.Warn("invite_email_failed", "email", email, "error", err)
		return false
	}
	return true
}

// PurgeExpiredInvites deletes INVITED users whose latest invitation (or initial invite) is older than InviteRetentionTTL (168h).
func (s *IAMService) PurgeExpiredInvites(ctx context.Context) (int, error) {
	return s.PurgeExpiredInvitesAt(ctx, time.Now().UTC())
}

// PurgeExpiredInvitesAt deletes unaccepted INVITED users older than InviteRetentionTTL relative to now.
func (s *IAMService) PurgeExpiredInvitesAt(ctx context.Context, now time.Time) (int, error) {
	if s.db == nil {
		return 0, nil
	}
	cutoff := now.UTC().Add(-s.cfg.InviteRetentionTTL)
	var purged []struct {
		ID    uuid.UUID `bun:"id"`
		Email string    `bun:"email"`
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewRaw(`
			DELETE FROM users AS u
			WHERE u.status = ?
			  AND COALESCE(
			    (SELECT MAX(ut.created_at) FROM user_tokens AS ut WHERE ut.user_id = u.id AND ut.type = ?),
			    u.created_at
			  ) <= ?
			RETURNING u.id, u.email
		`, models.UserStatusInvited, models.TokenTypeInvite, cutoff).Scan(ctx, &purged); err != nil {
			return err
		}
		for _, p := range purged {
			if err := enqueuePendingEmailScrubTx(ctx, tx, p.Email); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, p := range purged {
		s.invalidateUserCache(ctx, p.ID)
		s.flushPendingEmailScrub(ctx, p.Email)
		slog.Info("expired_invite_purged", "user_id", p.ID)
	}
	return len(purged), nil
}

// PurgeExpiredTokens prunes expired refresh tokens, refresh tokens revoked more than 7 days ago
// (retaining recent revocations for reuse-family detection), and expired/used user tokens older than 7 days.
func (s *IAMService) PurgeExpiredTokens(ctx context.Context) (int64, int64, error) {
	if s.db == nil {
		return 0, 0, nil
	}
	now := time.Now().UTC()
	revokedCutoff := now.Add(-7 * 24 * time.Hour)

	resRT, err := s.db.NewDelete().
		Model((*models.RefreshToken)(nil)).
		Where("expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)", now, revokedCutoff).
		Exec(ctx)
	if err != nil {
		return 0, 0, err
	}
	rtDeleted, _ := resRT.RowsAffected()

	resUT, err := s.db.NewDelete().
		Model((*models.UserToken)(nil)).
		Where("expires_at < ? OR (used_at IS NOT NULL AND used_at < ?)", revokedCutoff, revokedCutoff).
		Exec(ctx)
	if err != nil {
		return rtDeleted, 0, err
	}
	utDeleted, _ := resUT.RowsAffected()
	return rtDeleted, utDeleted, nil
}

// DeleteOwnAccount permanently deletes the authenticated non-admin user's profile.
// Platform Administrators cannot self-delete. Deleting a Site Operator removes only their
// user record and memberships; sites remain intact for other Site Operators and Platform Admins.
func (s *IAMService) DeleteOwnAccount(ctx context.Context, userID uuid.UUID, currentPassword string) error {
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if u.IsPlatformAdmin {
		return fmt.Errorf("%w: platform administrators cannot delete their own profile", ErrForbidden)
	}
	if u.Status != models.UserStatusActive || u.PasswordHash == nil {
		return ErrUserDisabled
	}
	ok, verr := password.VerifyContext(ctx, currentPassword, *u.PasswordHash)
	if errors.Is(verr, password.ErrBusy) {
		return ErrTooManyRequests
	}
	if verr != nil || !ok {
		return ErrInvalidCurrentPassword
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*models.User)(nil)).
			Where("id = ? AND is_platform_admin = FALSE", userID).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return enqueuePendingEmailScrubTx(ctx, tx, u.Email)
	}); err != nil {
		return err
	}
	s.invalidateUserCache(ctx, userID)
	s.notifyWebviewUserRevoked(ctx, userID)
	s.flushPendingEmailScrub(ctx, u.Email)
	slog.Info("user_self_deleted", "user_id", u.ID)
	return nil
}

func (s *IAMService) UpdateUser(ctx context.Context, userID uuid.UUID, status *string, isPlatformAdmin *bool) (*models.User, error) {
	u := new(models.User)
	var wasAdmin bool
	mayLoseActiveAdmin := (status != nil && *status != models.UserStatusActive) || (isPlatformAdmin != nil && !*isPlatformAdmin)

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Lock active admins in deterministic ID order before locking the target row so concurrent
		// admin demotions/disables never deadlock and never leave zero active Platform Admins.
		if mayLoseActiveAdmin {
			if err := ensureAnotherActiveAdmin(ctx, tx, userID); err != nil {
				return err
			}
		}
		if err := tx.NewSelect().Model(u).Where("id = ?", userID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		wasAdmin = u.IsPlatformAdmin
		cols := []string{"updated_at"}
		if status != nil && *status != u.Status {
			if u.Status == models.UserStatusInvited {
				return fmt.Errorf("%w: invited user status cannot be changed until the invitation is accepted", ErrConflict)
			}
			if *status == models.UserStatusActive && u.PasswordHash == nil {
				return fmt.Errorf("%w: user cannot be activated without a password", ErrConflict)
			}
			u.Status = *status
			cols = append(cols, "status")
		}
		if isPlatformAdmin != nil {
			u.IsPlatformAdmin = *isPlatformAdmin
			cols = append(cols, "is_platform_admin")
		}
		u.UpdatedAt = time.Now().UTC()
		if _, err := tx.NewUpdate().Model(u).Column(cols...).WherePK().Exec(ctx); err != nil {
			return err
		}
		// Platform Administrators act as Site Operators on all sites and sub-sites implicitly and never hold explicit site roles.
		if !wasAdmin && u.IsPlatformAdmin {
			if _, err := tx.NewDelete().Model((*models.SiteMembership)(nil)).Where("user_id = ?", u.ID).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().Model((*models.SitePortalMember)(nil)).Where("user_id = ?", u.ID).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if u.Status == models.UserStatusDisabled || (wasAdmin && !u.IsPlatformAdmin) {
		_, _ = s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", time.Now().UTC()).
			Where("user_id = ? AND revoked_at IS NULL", u.ID).
			Exec(ctx)
	}
	s.invalidateUserCache(ctx, u.ID)
	if u.Status == models.UserStatusDisabled || (wasAdmin && !u.IsPlatformAdmin) {
		s.notifyWebviewUserRevoked(ctx, userID)
	}
	return u, nil
}

func (s *IAMService) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	var deletedEmail string
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := ensureAnotherActiveAdmin(ctx, tx, userID); err != nil {
			return err
		}
		var deleted []models.User
		_, err := tx.NewDelete().Model((*models.User)(nil)).
			Where("id = ?", userID).
			Returning("email").
			Exec(ctx, &deleted)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if len(deleted) == 0 {
			return ErrNotFound
		}
		deletedEmail = deleted[0].Email
		return enqueuePendingEmailScrubTx(ctx, tx, deletedEmail)
	})
	if err != nil {
		return err
	}
	s.invalidateUserCache(ctx, userID)
	s.notifyWebviewUserRevoked(ctx, userID)
	s.flushPendingEmailScrub(ctx, deletedEmail)
	return nil
}

// errLastActiveAdmin keeps the platform from being left without anyone who can reach the admin console.
var errLastActiveAdmin = fmt.Errorf("%w: at least one active platform administrator must remain", ErrConflict)

// ensureAnotherActiveAdmin fails unless an active Platform Admin other than userID exists. It locks every active
// admin row, so concurrent demotions/deletions of the last admins serialize: the later transaction re-reads the
// locked rows after the earlier one commits and sees its change. Non-admin targets pass trivially (the caller
// only needs this when userID may be an active admin, but the check is harmless otherwise).
func ensureAnotherActiveAdmin(ctx context.Context, tx bun.Tx, userID uuid.UUID) error {
	var ids []uuid.UUID
	if err := tx.NewSelect().Model((*models.User)(nil)).Column("id").
		Where("is_platform_admin = TRUE AND status = ?", models.UserStatusActive).
		Order("id ASC").
		For("UPDATE").
		Scan(ctx, &ids); err != nil {
		return err
	}
	targetIsAdmin := false
	for _, id := range ids {
		if id != userID {
			return nil
		}
		targetIsAdmin = true
	}
	if !targetIsAdmin {
		return nil
	}
	return errLastActiveAdmin
}

// Site and membership management

type AccessibleSite struct {
	Site           models.Site
	Role           string
	ScopeType      string // SITE | PORTAL
	ParentSiteID   *uuid.UUID
	ParentSiteName string
	Description    string
	LanSubnets     []string
}

// buildPortalAccessibleSite builds a portal's entry; cidrs are its endpoints, shown to its operators only.
func buildPortalAccessibleSite(p *models.SitePortal, parent *models.Site, role string, cidrs []string) AccessibleSite {
	caps := normalizePortalCapabilities(p.Capabilities, parent)
	parentID := parent.ID
	var vpnMode string
	var parentName string
	var lastHS *time.Time
	var limits internalclient.SiteLimits
	if role != models.RoleSiteOperator {
		cidrs = nil
	} else {
		vpnMode = parent.VPNMode
		parentName = parent.Name
		lastHS = parent.LastHandshakeAt
		limits = parent.Limits
	}
	return AccessibleSite{
		Site: models.Site{
			ID:              p.ID,
			Name:            p.Name,
			VPNMode:         vpnMode,
			VncEnabled:      caps.Vnc.Enabled,
			WebviewEnabled:  caps.Webview.Enabled,
			IsActive:        parent.IsActive && p.IsActive,
			Limits:          limits,
			Status:          parent.Status,
			HandshakeState:  parent.HandshakeState,
			LastHandshakeAt: lastHS,
			CreatedAt:       p.CreatedAt,
		},
		Role:           role,
		ScopeType:      "PORTAL",
		ParentSiteID:   &parentID,
		ParentSiteName: parentName,
		Description:    p.Description,
		LanSubnets:     cidrs,
	}
}

func (s *IAMService) ListAccessibleSites(ctx context.Context, userID uuid.UUID, isPlatformAdmin bool) ([]AccessibleSite, error) {
	if isPlatformAdmin {
		var sites []models.Site
		if err := s.db.NewSelect().Model(&sites).Order("name ASC").Scan(ctx); err != nil {
			return nil, err
		}
		ptrs := make([]*models.Site, len(sites))
		sitesByID := make(map[uuid.UUID]*models.Site, len(sites))
		for i := range sites {
			ptrs[i] = &sites[i]
			sitesByID[sites[i].ID] = &sites[i]
		}
		s.hydrateSitesRuntime(ctx, ptrs)

		var portals []models.SitePortal
		if err := s.db.NewSelect().Model(&portals).Order("name ASC").Scan(ctx); err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, len(portals))
		for i, p := range portals {
			ids[i] = p.ID
		}
		cidrsByPortal, err := s.portalCIDRsByID(ctx, ids)
		if err != nil {
			return nil, err
		}

		out := make([]AccessibleSite, 0, len(sites)+len(portals))
		for _, site := range sites {
			out = append(out, AccessibleSite{Site: site, Role: models.RoleSiteOperator, ScopeType: "SITE"})
		}
		for i := range portals {
			parent := sitesByID[portals[i].SiteID]
			if parent == nil {
				continue
			}
			out = append(out, buildPortalAccessibleSite(&portals[i], parent, models.RoleSiteOperator, cidrsByPortal[portals[i].ID]))
		}
		return out, nil
	}

	var memberships []models.SiteMembership
	err := s.db.NewSelect().Model(&memberships).
		Relation("Site").
		Where("sm.user_id = ?", userID).
		Order("site.name ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	operatorSiteIDs := make([]uuid.UUID, 0)
	operatorSitesByID := make(map[uuid.UUID]*models.Site)
	for _, m := range memberships {
		if m.Site != nil && m.Role == models.RoleSiteOperator {
			operatorSiteIDs = append(operatorSiteIDs, m.Site.ID)
			operatorSitesByID[m.Site.ID] = m.Site
		}
	}

	var opPortals []models.SitePortal
	if len(operatorSiteIDs) > 0 {
		if err := s.db.NewSelect().Model(&opPortals).
			Where("site_id IN (?)", bun.List(operatorSiteIDs)).
			Order("name ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
	}

	var portalMemberships []models.SitePortalMember
	if err := s.db.NewSelect().Model(&portalMemberships).
		Relation("Portal").
		Relation("Portal.Site").
		Where("spm.user_id = ?", userID).
		Order("portal.name ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	ptrs := make([]*models.Site, 0, len(memberships)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site != nil {
			ptrs = append(ptrs, m.Site)
		}
	}
	for _, pm := range portalMemberships {
		if pm.Portal != nil && pm.Portal.Site != nil {
			ptrs = append(ptrs, pm.Portal.Site)
		}
	}
	s.hydrateSitesRuntime(ctx, ptrs)

	out := make([]AccessibleSite, 0, len(memberships)+len(opPortals)+len(portalMemberships))
	for _, m := range memberships {
		if m.Site != nil {
			out = append(out, AccessibleSite{Site: *m.Site, Role: m.Role, ScopeType: "SITE"})
		}
	}

	opPortalIDs := make([]uuid.UUID, len(opPortals))
	for i, p := range opPortals {
		opPortalIDs[i] = p.ID
	}
	cidrsByPortal, err := s.portalCIDRsByID(ctx, opPortalIDs)
	if err != nil {
		return nil, err
	}
	addedPortals := make(map[uuid.UUID]struct{}, len(opPortals)+len(portalMemberships))
	for i := range opPortals {
		p := &opPortals[i]
		parent := operatorSitesByID[p.SiteID]
		if parent == nil {
			continue
		}
		addedPortals[p.ID] = struct{}{}
		out = append(out, buildPortalAccessibleSite(p, parent, models.RoleSiteOperator, cidrsByPortal[p.ID]))
	}

	for _, pm := range portalMemberships {
		if pm.Portal == nil || pm.Portal.Site == nil {
			continue
		}
		p := pm.Portal
		if _, dup := addedPortals[p.ID]; dup {
			continue
		}
		parent := p.Site
		if !p.IsActive {
			continue
		}
		addedPortals[p.ID] = struct{}{}
		out = append(out, buildPortalAccessibleSite(p, parent, models.RoleSiteMember, nil))
	}
	return out, nil
}

func (s *IAMService) GetSiteForUser(ctx context.Context, siteID, userID uuid.UUID, isPlatformAdmin bool) (*AccessibleSite, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// Not a physical site: resolve as a sub-site portal (member OR parent operator/admin).
		portal := new(models.SitePortal)
		if pErr := s.db.NewSelect().Model(portal).Where("id = ?", siteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		parent := new(models.Site)
		if pErr := s.db.NewSelect().Model(parent).Where("id = ?", portal.SiteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		s.hydrateSiteRuntime(ctx, parent)

		isParentOp := isPlatformAdmin
		if !isParentOp {
			sm := new(models.SiteMembership)
			if err := s.db.NewSelect().Model(sm).Where("site_id = ? AND user_id = ? AND role = ?", parent.ID, userID, models.RoleSiteOperator).Scan(ctx); err == nil {
				isParentOp = true
			}
		}
		role := models.RoleSiteOperator
		if !isParentOp {
			if !portal.IsActive {
				return nil, ErrForbidden
			}
			pm := new(models.SitePortalMember)
			if err := s.db.NewSelect().Model(pm).Where("portal_id = ? AND user_id = ?", portal.ID, userID).Scan(ctx); err != nil {
				return nil, ErrForbidden
			}
			role = models.RoleSiteMember
		}
		var cidrs []string
		if role == models.RoleSiteOperator {
			_, cidrs, _ = s.loadPortalEndpoints(ctx, portal.ID)
		}
		acc := buildPortalAccessibleSite(portal, parent, role, cidrs)
		return &acc, nil
	}
	if isPlatformAdmin {
		s.hydrateSiteRuntime(ctx, site)
		return &AccessibleSite{Site: *site, Role: models.RoleSiteOperator, ScopeType: "SITE"}, nil
	}
	m := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx); err != nil {
		return nil, ErrForbidden
	}
	s.hydrateSiteRuntime(ctx, site)
	return &AccessibleSite{Site: *site, Role: m.Role, ScopeType: "SITE"}, nil
}

func (s *IAMService) CheckSiteRole(ctx context.Context, siteID, userID uuid.UUID, isPlatformAdmin bool) (string, bool, error) {
	if isPlatformAdmin {
		return models.RoleSiteOperator, true, nil
	}
	m := new(models.SiteMembership)
	err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx)
	if err == nil {
		return m.Role, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	// Check if siteID is a sub-site portal whose parent physical site this user operates.
	portal, pErr := s.findPortalByID(ctx, siteID)
	if pErr != nil {
		if errors.Is(pErr, ErrNotFound) {
			return "", false, nil
		}
		return "", false, pErr
	}
	pm := new(models.SiteMembership)
	err = s.db.NewSelect().Model(pm).Where("site_id = ? AND user_id = ? AND role = ?", portal.SiteID, userID, models.RoleSiteOperator).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return models.RoleSiteOperator, true, nil
}

type CreateSiteInput struct {
	Name               string
	Slug               string
	VPNMode            string // EXTERNAL (default) | MANAGED
	VPNNodeID          *uuid.UUID
	TunnelNodeID       *uuid.UUID
	VPNSubnetCIDR      string
	VPNListenPort      int
	VPNMTU             int
	WireguardConf      string
	OverrideAllowedIPs []string
	VncEnabled         bool
	WebviewEnabled     bool
	Activate           bool
	Limits             internalclient.SiteLimits
}

func (s *IAMService) CreateSite(ctx context.Context, in CreateSiteInput) (*models.Site, []string, error) {
	if err := in.Limits.Validate(); err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	if strings.EqualFold(strings.TrimSpace(in.VPNMode), models.VPNModeManaged) {
		return s.createManagedSite(ctx, in)
	}
	parsed, err := wireguard.ParseAndNormalize(ctx, in.WireguardConf, wireguard.Options{
		ReservedCIDRs:      s.cfg.ReservedCIDRs,
		OverrideAllowedIPs: in.OverrideAllowedIPs,
		SkipDNSCheck:       s.cfg.SkipDNSCheck,
	})
	if err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	enc, err := s.wgCipher.Encrypt([]byte(parsed.NormalizedConf))
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt wireguard conf: %w", err)
	}

	slug := sanitizeSlug(in.Slug)
	if slug == "" {
		slug = sanitizeSlug(in.Name)
	}

	var site *models.Site
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		tunnelNode, grpcPort, err := s.resolveTunnelNodeAndPortTx(ctx, tx, in.TunnelNodeID)
		if err != nil {
			return err
		}
		site = &models.Site{
			ID:                     uuid.New(),
			Name:                   strings.TrimSpace(in.Name),
			Slug:                   slug,
			VPNMode:                models.VPNModeExternal,
			TunnelNodeID:           tunnelNode.ID,
			TunnelGRPCPort:         grpcPort,
			WireguardConfEncrypted: enc,
			WireguardMeta:          parsed.Meta,
			VncEnabled:             in.VncEnabled,
			WebviewEnabled:         in.WebviewEnabled,
			IsActive:               in.Activate,
			Limits:                 in.Limits,
			Status:                 "UNKNOWN",
			HandshakeState:         "UNSPECIFIED",
		}
		if _, err := tx.NewInsert().Model(site).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	if site.IsActive {
		if err := s.syncRunner(ctx, site, parsed.NormalizedConf); err != nil {
			slog.Warn("runner_sync_on_create_failed", "site_id", site.ID, "error", err)
		}
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, parsed.Warnings, nil
}

func (s *IAMService) UpdateSiteSettings(ctx context.Context, siteID uuid.UUID, name *string, vnc, webview *bool, limits *internalclient.SiteLimits) (*models.Site, error) {
	if limits != nil {
		if err := limits.Validate(); err != nil {
			return nil, api.WrapValidationError(err)
		}
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if len(trimmed) < 2 || len(trimmed) > 100 {
			return nil, api.NewValidationError("site name must be 2 to 100 characters")
		}
		name = &trimmed
	}
	site := new(models.Site)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(site).Where("id = ?", siteID).For("UPDATE").Scan(ctx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		cols := []string{"updated_at"}
		if name != nil {
			site.Name = *name
			cols = append(cols, "name")
		}
		if vnc != nil {
			site.VncEnabled = *vnc
			cols = append(cols, "vnc_enabled")
		}
		if webview != nil {
			site.WebviewEnabled = *webview
			cols = append(cols, "webview_enabled")
		}
		if limits != nil {
			site.Limits = *limits
			cols = append(cols, "limits")
		}
		site.UpdatedAt = time.Now().UTC()
		_, err := tx.NewUpdate().Model(site).Column(cols...).WherePK().Exec(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

// OperatorRenameSite lets a Site Operator rename a physical site (sub-sites use UpdateSitePortal).
func (s *IAMService) OperatorRenameSite(ctx context.Context, siteID uuid.UUID, name string) (*models.Site, error) {
	trimmed := strings.TrimSpace(name)
	if len(trimmed) < 2 || len(trimmed) > 100 {
		return nil, api.NewValidationError("site name must be 2 to 100 characters")
	}
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	site.Name = trimmed
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).
		Column("name", "updated_at").
		WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

func (s *IAMService) UpdateSiteConf(ctx context.Context, siteID uuid.UUID, rawConf string, overrideAllowedIPs []string) (*models.Site, []string, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if site.VPNMode == models.VPNModeManaged {
		return nil, nil, api.NewValidationError("managed VPN sites auto-generate their WireRelay config; use peer key rotation instead")
	}
	parsed, err := wireguard.ParseAndNormalize(ctx, rawConf, wireguard.Options{
		ReservedCIDRs:      s.cfg.ReservedCIDRs,
		OverrideAllowedIPs: overrideAllowedIPs,
		SkipDNSCheck:       s.cfg.SkipDNSCheck,
	})
	if err != nil {
		return nil, nil, api.WrapValidationError(err)
	}
	enc, err := s.wgCipher.Encrypt([]byte(parsed.NormalizedConf))
	if err != nil {
		return nil, nil, err
	}
	site.WireguardConfEncrypted = enc
	site.WireguardMeta = parsed.Meta
	site.UpdatedAt = time.Now().UTC()

	var (
		affectedPortals []uuid.UUID
		prunedCount     int
	)
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model(site).
			Column("wireguard_conf_encrypted", "wireguard_meta", "updated_at").
			WherePK().Exec(ctx); err != nil {
			return err
		}
		var pErr error
		affectedPortals, prunedCount, pErr = pruneOutOfBoundsPortalEndpointsTx(ctx, tx, site)
		return pErr
	}); err != nil {
		return nil, nil, err
	}

	warnings := append([]string(nil), parsed.Warnings...)
	if prunedCount > 0 {
		warnings = append(warnings, fmt.Sprintf("Removed %d sub-site endpoint(s) outside updated parent LAN subnets.", prunedCount))
	}

	runnerSynced := false
	if site.IsActive {
		if err := s.syncRunner(ctx, site, parsed.NormalizedConf); err != nil {
			slog.Warn("runner_sync_on_conf_rotate_failed", "site_id", site.ID, "error", err)
		} else {
			runnerSynced = true
		}
	}
	if len(affectedPortals) > 0 {
		warnings = append(warnings, s.syncAffectedPortals(ctx, site.ID, affectedPortals, !runnerSynced)...)
	}
	s.invalidateSiteCache(ctx, site.ID)
	s.hydrateSiteRuntime(ctx, site)
	return site, warnings, nil
}

// SetSiteActive commits the flag first; a failed runner push after that is returned as a warning (the tunnel node
// converges on its next desired-state pull) instead of an error that would hide the committed change.
func (s *IAMService) SetSiteActive(ctx context.Context, siteID uuid.UUID, active bool) (*models.Site, []string, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	plainConf, err := s.wgCipher.Decrypt(site.WireguardConfEncrypted)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt site conf: %w", err)
	}
	site.IsActive = active
	site.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(site).Column("is_active", "updated_at").WherePK().Exec(ctx); err != nil {
		return nil, nil, err
	}
	s.invalidateSiteCache(ctx, site.ID)
	var warnings []string
	if err := s.syncRunner(ctx, site, string(plainConf)); err != nil {
		slog.Warn("runner_sync_on_site_active_failed", "site_id", site.ID, "active", active, "error", err)
		warnings = append(warnings, "Site state saved, but its tunnel node could not be updated right now. It will apply the change on its next sync.")
	}
	s.hydrateSiteRuntime(ctx, site)
	return site, warnings, nil
}

func (s *IAMService) DeleteSite(ctx context.Context, siteID uuid.UUID) error {
	// Resolve everything the cleanup needs while the site row (and its cascaded VPN server row) still exists.
	site := new(models.Site)
	_ = s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx)
	tunnelClient := s.tunnelClientForSite(ctx, site)
	portalIDs := s.childPortalIDs(ctx, siteID)
	cleanup := []siteCleanupCall{
		{"tunnel-node", tunnelClient, "/runners/" + siteID.String()},
		{"webview-engine", s.webview, "/internal/sites/" + siteID.String() + "/data"},
		{"webvnc-proxy", s.webvnc, "/internal/sites/" + siteID.String() + "/data"},
	}
	if _, node, err := s.loadSiteVPNServerWithNode(ctx, siteID); err == nil {
		cleanup = append(cleanup, siteCleanupCall{"vpn-node " + node.Name, s.vpnNodeClient(node), "/vpn-servers/" + siteID.String()})
	}

	res, err := s.db.NewDelete().Model((*models.Site)(nil)).Where("id = ?", siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.invalidateSiteCache(ctx, siteID, portalIDs...)
	if s.vk != nil {
		_ = s.vk.Del(ctx,
			valkey.KeyRunnerRuntime(siteID),
			valkey.KeyVPNRuntime(siteID),
			valkey.KeyWebviewLatest(siteID),
			valkey.KeyWebviewRuntime(siteID),
			valkey.KeyVncActiveSessions(siteID),
		)
	}
	// Remote cleanup is best-effort and slow (an unreachable node costs 10-20 s per call), so it runs after the
	// response, in parallel. Whatever it misses converges anyway: nodes remove runner and VPN containers absent from
	// their desired state, and webview-engine and webvnc-proxy sweep orphaned site data hourly.
	go s.cleanupDeletedSite(context.WithoutCancel(ctx), siteID, cleanup)
	return nil
}

type siteCleanupCall struct {
	target string
	client *internalclient.HTTPClient
	path   string
}

func (s *IAMService) cleanupDeletedSite(ctx context.Context, siteID uuid.UUID, calls []siteCleanupCall) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	for _, c := range calls {
		if c.client == nil || c.client.BaseURL == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.client.DoJSON(ctx, http.MethodDelete, c.path, nil, nil); err != nil {
				slog.Warn("site_delete_cleanup_failed", "target", c.target, "site_id", siteID, "error", err)
			}
		}()
	}
	wg.Wait()
}

func (s *IAMService) ListSiteMembers(ctx context.Context, siteID uuid.UUID) ([]models.SiteMembership, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		var pms []models.SitePortalMember
		if err := s.db.NewSelect().
			Model(&pms).
			Relation("User").
			Where("spm.portal_id = ?", portal.ID).
			Order("spm.created_at ASC").
			Scan(ctx); err != nil {
			return nil, err
		}
		out := make([]models.SiteMembership, 0, len(pms))
		for _, pm := range pms {
			if pm.User != nil && pm.User.IsPlatformAdmin {
				continue
			}
			out = append(out, models.SiteMembership{
				ID:        pm.ID,
				SiteID:    portal.ID,
				UserID:    pm.UserID,
				Role:      models.RoleSiteMember,
				CreatedAt: pm.CreatedAt,
				User:      pm.User,
			})
		}
		return out, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	var members []models.SiteMembership
	err := s.db.NewSelect().
		Model(&members).
		Relation("User").
		Where("sm.site_id = ?", siteID).
		Where(`"user".is_platform_admin = FALSE`).
		Order("sm.created_at ASC").
		Scan(ctx)
	return members, err
}

func (s *IAMService) UpsertSiteMember(ctx context.Context, siteID, userID uuid.UUID, role string) (*models.SiteMembership, error) {
	if role != models.RoleSiteOperator && role != models.RoleSiteMember {
		return nil, api.ValidationErrorf("invalid site role %q", role)
	}
	u, err := s.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.IsPlatformAdmin {
		return nil, api.NewValidationError("platform administrators already have operator access to all sites and cannot be assigned site roles")
	}
	exists, err := s.db.NewSelect().Model((*models.Site)(nil)).Where("id = ?", siteID).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	var prevRole string
	_ = s.db.NewSelect().
		Table("site_memberships").
		Column("role").
		Where("site_id = ? AND user_id = ?", siteID, userID).
		Scan(ctx, &prevRole)

	sm := &models.SiteMembership{
		ID:     uuid.New(),
		SiteID: siteID,
		UserID: userID,
		Role:   role,
	}
	_, err = s.db.NewInsert().Model(sm).
		On("CONFLICT (user_id, site_id) DO UPDATE").
		Set("role = EXCLUDED.role").
		Returning("*").
		Exec(ctx)
	if err == nil {
		s.invalidateMembershipCache(ctx, siteID, userID)
		if prevRole == models.RoleSiteOperator && role != models.RoleSiteOperator {
			s.notifyWebviewMemberRemoved(ctx, siteID, userID)
		}
	}
	return sm, err
}

func (s *IAMService) RemoveSiteMember(ctx context.Context, siteID, userID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.SiteMembership)(nil)).
		Where("site_id = ? AND user_id = ?", siteID, userID).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.invalidateMembershipCache(ctx, siteID, userID)
	s.notifyWebviewMemberRemoved(ctx, siteID, userID)
	return nil
}

// OperatorInviteSiteMember lets a Site Operator add an existing non-admin user
// OR invite a brand-new email directly to a site (or sub-site portal) with the SITE_MEMBER role only.
func (s *IAMService) OperatorInviteSiteMember(ctx context.Context, siteID uuid.UUID, email string) (*models.User, *models.SiteMembership, bool, bool, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		mv, createdNew, inviteSent, err := s.InvitePortalMember(ctx, portal.SiteID, portal.ID, email)
		if err != nil {
			return nil, nil, false, false, err
		}
		u := &models.User{ID: mv.UserID, Email: mv.Email, Status: mv.Status}
		sm := &models.SiteMembership{SiteID: portal.ID, UserID: mv.UserID, Role: models.RoleSiteMember, CreatedAt: mv.CreatedAt}
		return u, sm, createdNew, inviteSent, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, false, false, err
	}

	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" {
		return nil, nil, false, false, api.NewValidationError("email is required")
	}
	existing := new(models.User)
	err := s.db.NewSelect().Model(existing).Where("email = ?", normEmail).Scan(ctx)

	if err == nil {
		if existing.IsPlatformAdmin {
			return nil, nil, false, false, api.NewValidationError("platform administrators already have operator access to all sites and cannot be added as site members")
		}
		// User already exists: ensure membership on site (never downgrade an existing SITE_OPERATOR).
		sm := new(models.SiteMembership)
		mErr := s.db.NewSelect().Model(sm).Where("site_id = ? AND user_id = ?", siteID, existing.ID).Scan(ctx)
		if mErr == nil {
			return existing, sm, false, false, nil
		}
		if !errors.Is(mErr, sql.ErrNoRows) {
			return nil, nil, false, false, mErr
		}
		sm = &models.SiteMembership{
			ID:     uuid.New(),
			SiteID: siteID,
			UserID: existing.ID,
			Role:   models.RoleSiteMember,
		}
		if _, err := s.db.NewInsert().Model(sm).Exec(ctx); err != nil {
			return nil, nil, false, false, err
		}
		s.invalidateMembershipCache(ctx, siteID, existing.ID)
		return existing, sm, false, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, false, err
	}

	// Brand-new email: create INVITED user + SITE_MEMBER membership + send invite email.
	u, sent, err := s.CreateInvitedUser(ctx, normEmail, false, []InitialMembership{
		{SiteID: siteID, Role: models.RoleSiteMember},
	})
	if err != nil {
		return nil, nil, false, false, err
	}
	s.invalidateMembershipCache(ctx, siteID, u.ID)
	sm := &models.SiteMembership{SiteID: siteID, UserID: u.ID, Role: models.RoleSiteMember}
	return u, sm, true, sent, nil
}

// OperatorRemoveSiteMember revokes a SITE_MEMBER's access to siteID (or sub-site portal) without deleting the user.
// Strictly limited to SITE_MEMBER rows; removing a SITE_OPERATOR happens only via the Platform Admin API.
func (s *IAMService) OperatorRemoveSiteMember(ctx context.Context, siteID, targetUserID uuid.UUID) error {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		return s.RemovePortalMember(ctx, portal.SiteID, portal.ID, targetUserID)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}

	sm := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(sm).Relation("User").Where("sm.site_id = ? AND sm.user_id = ?", siteID, targetUserID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if sm.Role != models.RoleSiteMember || (sm.User != nil && sm.User.IsPlatformAdmin) {
		return ErrForbidden
	}
	_, err := s.db.NewDelete().Model(sm).WherePK().Exec(ctx)
	if err == nil {
		s.invalidateMembershipCache(ctx, siteID, targetUserID)
		s.notifyWebviewMemberRemoved(ctx, siteID, targetUserID)
	}
	return err
}

// OperatorResendInvite resends the invitation email for an INVITED SITE_MEMBER of siteID (or sub-site portal).
// Strictly limited to non-admin SITE_MEMBER rows; resending invites for SITE_OPERATORs or admins
// happens via the Platform Admin API.
func (s *IAMService) OperatorResendInvite(ctx context.Context, siteID, targetUserID uuid.UUID) (bool, error) {
	if portal, err := s.findPortalByID(ctx, siteID); err == nil {
		return s.ResendPortalMemberInvite(ctx, portal.SiteID, portal.ID, targetUserID)
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}

	sm := new(models.SiteMembership)
	if err := s.db.NewSelect().Model(sm).Relation("User").Where("sm.site_id = ? AND sm.user_id = ?", siteID, targetUserID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if sm.Role != models.RoleSiteMember || (sm.User != nil && sm.User.IsPlatformAdmin) {
		return false, ErrForbidden
	}
	return s.ResendInvite(ctx, targetUserID)
}

func (s *IAMService) notifyWebviewMemberRemoved(ctx context.Context, siteID, userID uuid.UUID) {
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	path := fmt.Sprintf("/internal/sites/%s/members/%s", siteID.String(), userID.String())
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(nctx, http.MethodDelete, path, nil, nil); err != nil {
			slog.Warn("downstream_member_removed_hook_failed", "target", name, "site_id", siteID, "user_id", userID, "error", err)
		}
	}
}

func (s *IAMService) notifyWebviewUserRevoked(ctx context.Context, userID uuid.UUID) {
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	path := fmt.Sprintf("/internal/users/%s", userID.String())
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(nctx, http.MethodDelete, path, nil, nil); err != nil {
			slog.Warn("downstream_user_revoked_hook_failed", "target", name, "user_id", userID, "error", err)
		}
	}
}

func enqueuePendingEmailScrubTx(ctx context.Context, tx bun.Tx, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	_, err := tx.NewInsert().Model(&models.PendingEmailScrub{Email: email}).
		On("CONFLICT (email) DO NOTHING").
		Exec(ctx)
	return err
}

// flushPendingEmailScrub attempts an immediate scrub using a detached context so client disconnects
// cannot cancel delivery. On success, the durable pending row is deleted; otherwise ProcessPendingEmailScrubs retries it.
func (s *IAMService) flushPendingEmailScrub(ctx context.Context, email string) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || s.webview == nil || s.webview.BaseURL == "" {
		return
	}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := s.webview.DoJSON(nctx, http.MethodPost, "/internal/users/scrub-email", internalclient.ScrubUserEmailRequest{
		Email: email,
	}, nil); err != nil {
		slog.Warn("downstream_user_email_scrub_deferred", "error", err)
		return
	}
	if s.db != nil {
		dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer dcancel()
		if _, err := s.db.NewDelete().Model((*models.PendingEmailScrub)(nil)).Where("email = ?", email).Exec(dctx); err != nil {
			slog.Warn("delete_pending_email_scrub_failed", "error", err)
		}
	}
}

// ProcessPendingEmailScrubs retries any queued deleted-user email scrubs that previously failed
// while webview-engine was unreachable.
func (s *IAMService) ProcessPendingEmailScrubs(ctx context.Context) (int, error) {
	if s.db == nil || s.webview == nil || s.webview.BaseURL == "" {
		return 0, nil
	}
	var rows []models.PendingEmailScrub
	if err := s.db.NewSelect().Model(&rows).Order("created_at ASC").Limit(200).Scan(ctx); err != nil {
		return 0, err
	}
	completed := 0
	for _, row := range rows {
		nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := s.webview.DoJSON(nctx, http.MethodPost, "/internal/users/scrub-email", internalclient.ScrubUserEmailRequest{
			Email: row.Email,
		}, nil)
		cancel()
		if err != nil {
			slog.Warn("retry_pending_email_scrub_failed", "error", err)
			continue
		}
		if _, err := s.db.NewDelete().Model((*models.PendingEmailScrub)(nil)).Where("email = ?", row.Email).Exec(ctx); err != nil {
			slog.Warn("delete_pending_email_scrub_failed", "error", err)
			continue
		}
		completed++
	}
	return completed, nil
}

func escapeILIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// InternalLookupUsers returns current email addresses for the requested user IDs and/or matching user IDs
// for a case-insensitive email substring query. Deleted users are omitted.
func (s *IAMService) InternalLookupUsers(ctx context.Context, userIDs []uuid.UUID, query string) (map[string]string, []uuid.UUID, error) {
	emails := make(map[string]string)
	if len(userIDs) > 0 {
		ids := userIDs
		if len(ids) > 500 {
			ids = ids[:500]
		}
		var users []models.User
		if err := s.db.NewSelect().Model(&users).
			Column("id", "email").
			Where("id IN (?)", bun.List(ids)).
			Scan(ctx); err != nil {
			return nil, nil, err
		}
		for _, u := range users {
			emails[u.ID.String()] = u.Email
		}
	}

	var matching []uuid.UUID
	if q := strings.TrimSpace(query); q != "" {
		var found []models.User
		if err := s.db.NewSelect().Model(&found).
			Column("id").
			Where("email ILIKE ? ESCAPE '\\'", "%"+escapeILIKE(q)+"%").
			Limit(200).
			Scan(ctx); err != nil {
			return nil, nil, err
		}
		matching = make([]uuid.UUID, len(found))
		for i, u := range found {
			matching[i] = u.ID
		}
	}

	return emails, matching, nil
}

// Runner orchestrator integration and internal API helpers

func (s *IAMService) syncRunner(ctx context.Context, site *models.Site, normalizedConf string) error {
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return nil
	}
	desired := "STOPPED"
	if site.IsActive {
		desired = "RUNNING"
	}
	tokens, tokensFP, err := s.buildSiteTokenPolicies(ctx, site)
	if err != nil {
		slog.Warn("build_site_token_policies_failed", "site_id", site.ID, "error", err)
	}
	_, err = client.DoJSON(ctx, http.MethodPut, "/runners/"+site.ID.String(), internalclient.EnsureRunnerRequest{
		Conf:              normalizedConf,
		ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
		TokensFingerprint: tokensFP,
		Tokens:            tokens,
		DesiredState:      desired,
		GRPCPort:          site.TunnelGRPCPort,
	}, nil)
	return err
}

func (s *IAMService) ListRunners(ctx context.Context) ([]internalclient.RunnerRecord, error) {
	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	var nodes []models.VPNNode
	_ = s.db.NewSelect().Model(&nodes).Scan(ctx)
	nodeByID := make(map[uuid.UUID]models.VPNNode, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}

	// Collect live runner records from all tunnel-enabled orchestrator nodes (best-effort)
	bySite := make(map[uuid.UUID]internalclient.RunnerRecord, len(sites))
	for _, n := range nodes {
		if !n.EnableTunnels || n.APIURL == "" {
			continue
		}
		var nodeRunners []internalclient.RunnerRecord
		if _, err := s.vpnNodeClient(&n).DoJSON(ctx, http.MethodGet, "/runners", nil, &nodeRunners); err != nil {
			slog.Debug("list_runners_node_unreachable", "node", n.Name, "error", err)
			continue
		}
		for _, rec := range nodeRunners {
			idCopy := n.ID
			rec.NodeID = &idCopy
			rec.NodeName = n.Name
			rec.NodeLabel = n.Label
			bySite[rec.SiteID] = rec
		}
	}
	out := make([]internalclient.RunnerRecord, 0, len(sites))
	for _, site := range sites {
		if rec, ok := bySite[site.ID]; ok {
			if rec.GRPCPort == 0 {
				rec.GRPCPort = site.TunnelGRPCPort
			}
			out = append(out, rec)
			continue
		}
		// Fallback from Main Server site metadata + Valkey telemetry (e.g. if remote orchestrator is temporarily offline)
		desired := "STOPPED"
		status := "OFFLINE"
		if site.IsActive {
			desired = "RUNNING"
			status = "UNKNOWN"
		}
		rec := internalclient.RunnerRecord{
			ID:              site.ID,
			SiteID:          site.ID,
			ContainerName:   fmt.Sprintf("site-runner-%s", site.ID.String()),
			ConfFingerprint: site.WireguardMeta.ConfFingerprint,
			DesiredState:    desired,
			Status:          status,
			HandshakeState:  "UNSPECIFIED",
			GRPCPort:        site.TunnelGRPCPort,
		}
		if n, ok := nodeByID[site.TunnelNodeID]; ok {
			idCopy := n.ID
			rec.NodeID = &idCopy
			rec.NodeName = n.Name
			rec.NodeLabel = n.Label
		}
		if s.vk != nil {
			if rt, ok, err := valkey.GetJSON[valkey.RunnerRuntime](ctx, s.vk, valkey.KeyRunnerRuntime(site.ID)); err == nil && ok {
				rec.ContainerID = rt.ContainerID
				rec.ObservedState = rt.ObservedState
				rec.Configured = rt.Configured
				if rt.Status != "" {
					rec.Status = rt.Status
				}
				if rt.HandshakeState != "" {
					rec.HandshakeState = rt.HandshakeState
				}
				rec.HandshakeAgeSeconds = rt.HandshakeAgeSeconds
				rec.LastHandshakeAt = rt.LastHandshakeAt
				rec.LastCheckedAt = rt.LastCheckedAt
				rec.LastReconciledAt = rt.LastReconciledAt
				rec.LastError = rt.LastError
				rec.Stats = rt.Stats
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *IAMService) GetRunner(ctx context.Context, siteID uuid.UUID) (*internalclient.RunnerRecord, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("id = ?", site.TunnelNodeID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	var out internalclient.RunnerRecord
	code, err := s.vpnNodeClient(node).DoJSON(ctx, http.MethodGet, "/runners/"+siteID.String(), nil, &out)
	if err != nil {
		if code == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	out.NodeID = &node.ID
	out.NodeName = node.Name
	out.NodeLabel = node.Label
	if out.GRPCPort == 0 {
		out.GRPCPort = site.TunnelGRPCPort
	}
	return &out, nil
}

func (s *IAMService) GetSiteByID(ctx context.Context, siteID uuid.UUID) (*models.Site, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)
	return site, nil
}

type ActiveVncSessionView struct {
	valkey.VncActiveSession
	UserEmail string `json:"userEmail,omitempty"`
}

type SiteCacheMetrics struct {
	WebviewSampleCount    int   `json:"webviewSampleCount"`
	GoodSamples           int   `json:"goodSamples"`
	StaleSamples          int   `json:"staleSamples"`
	BadSamples            int   `json:"badSamples"`
	SampleCacheTTLSeconds int64 `json:"sampleCacheTtlSeconds"`
	AuthzCacheEntries     int   `json:"authzCacheEntries"`
}

type SiteTSDBMetrics struct {
	Available          bool  `json:"available"`
	DatabaseBytes      int64 `json:"databaseBytes"`
	TrackedTablesBytes int64 `json:"trackedTablesBytes"`
	internalclient.SiteTSDBUsage
}

type SiteRuntimeMetrics struct {
	Site              models.Site                 `json:"-"`
	Webview           *valkey.WebviewRuntime      `json:"webview,omitempty"`
	Cache             SiteCacheMetrics            `json:"cache"`
	TSDB              *SiteTSDBMetrics            `json:"tsdb,omitempty"`
	VncActiveSessions []ActiveVncSessionView      `json:"vncActiveSessions"`
	PendingAlarms     []valkey.AlarmPendingRecord `json:"pendingAlarms"`
	CollectedAt       time.Time                   `json:"collectedAt"`
}

// GetTSDBUsage returns per-site TimescaleDB storage and sample usage (Platform Admin).
// Reads directly from the shared 60s Valkey cache when warm, falling back to webview-engine internal API.
func (s *IAMService) GetTSDBUsage(ctx context.Context) (*internalclient.TSDBUsageReport, error) {
	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[internalclient.TSDBUsageReport](ctx, s.vk, valkey.KeyTSDBUsageCache()); err == nil && ok {
			return &cached, nil
		}
	}
	if s.webview == nil || s.webview.BaseURL == "" {
		return &internalclient.TSDBUsageReport{
			Available:   false,
			Sites:       []internalclient.SiteTSDBUsage{},
			CollectedAt: time.Now().UTC(),
		}, nil
	}
	var report internalclient.TSDBUsageReport
	if _, err := s.webview.DoJSON(ctx, http.MethodGet, "/internal/history/usage", nil, &report); err != nil {
		return nil, err
	}
	if report.Sites == nil {
		report.Sites = []internalclient.SiteTSDBUsage{}
	}
	return &report, nil
}

// GetSiteRuntimeMetrics aggregates application-level Valkey runtime telemetry for a single site (Platform Admin).
func (s *IAMService) GetSiteRuntimeMetrics(ctx context.Context, siteID uuid.UUID) (*SiteRuntimeMetrics, error) {
	site, err := s.GetSiteByID(ctx, siteID)
	if err != nil {
		return nil, err
	}

	out := &SiteRuntimeMetrics{
		Site: *site,
		Cache: SiteCacheMetrics{
			SampleCacheTTLSeconds: -2,
		},
		VncActiveSessions: []ActiveVncSessionView{},
		PendingAlarms:     []valkey.AlarmPendingRecord{},
		CollectedAt:       time.Now().UTC(),
	}

	if s.vk == nil {
		return out, nil
	}

	userIDSet := make(map[uuid.UUID]struct{})

	if wv, ok, err := valkey.GetJSON[valkey.WebviewRuntime](ctx, s.vk, valkey.KeyWebviewRuntime(siteID)); err == nil && ok {
		for _, sess := range wv.Sessions {
			userIDSet[sess.UserID] = struct{}{}
		}
		out.Webview = &wv
	}

	if sampleMap, err := valkey.HGetAllJSON[valkey.CachedSample](ctx, s.vk, valkey.KeyWebviewLatest(siteID)); err == nil && len(sampleMap) > 0 {
		out.Cache.WebviewSampleCount = len(sampleMap)
		for _, sm := range sampleMap {
			switch sm.Quality {
			case "GOOD":
				out.Cache.GoodSamples++
			case "STALE":
				out.Cache.StaleSamples++
			default:
				out.Cache.BadSamples++
			}
		}
	}
	if ttl, err := s.vk.TTLSeconds(ctx, valkey.KeyWebviewLatest(siteID)); err == nil {
		out.Cache.SampleCacheTTLSeconds = ttl
	}
	if authzCount, err := s.vk.CountByPrefix(ctx, valkey.PrefixAuthzSite(siteID)); err == nil {
		out.Cache.AuthzCacheEntries = authzCount
	}

	var vncRaw []valkey.VncActiveSession
	if sessMap, err := valkey.HGetAllJSON[valkey.VncActiveSession](ctx, s.vk, valkey.KeyVncActiveSessions(siteID)); err == nil && len(sessMap) > 0 {
		for _, sess := range sessMap {
			userIDSet[sess.UserID] = struct{}{}
			vncRaw = append(vncRaw, sess)
		}
	}

	// Resolve user emails once across both WebView WS sessions and active VNC sessions.
	userEmails := make(map[uuid.UUID]string, len(userIDSet))
	if len(userIDSet) > 0 {
		ids := make([]uuid.UUID, 0, len(userIDSet))
		for uid := range userIDSet {
			ids = append(ids, uid)
		}
		var users []models.User
		if err := s.db.NewSelect().Model(&users).Column("id", "email").Where("id IN (?)", bun.List(ids)).Scan(ctx); err == nil {
			for _, u := range users {
				userEmails[u.ID] = u.Email
			}
		}
	}

	if out.Webview != nil {
		for i := range out.Webview.Sessions {
			out.Webview.Sessions[i].UserEmail = userEmails[out.Webview.Sessions[i].UserID]
		}
	}
	for _, sess := range vncRaw {
		out.VncActiveSessions = append(out.VncActiveSessions, ActiveVncSessionView{
			VncActiveSession: sess,
			UserEmail:        userEmails[sess.UserID],
		})
	}

	if pendMap, err := valkey.HGetAllJSON[valkey.AlarmPendingRecord](ctx, s.vk, valkey.KeyAlarmPending()); err == nil {
		for _, rec := range pendMap {
			if rec.SiteID == siteID {
				out.PendingAlarms = append(out.PendingAlarms, rec)
			}
		}
	}

	if report, err := s.GetTSDBUsage(ctx); err == nil && report != nil {
		siteTSDB := &SiteTSDBMetrics{
			Available:          report.Available,
			DatabaseBytes:      report.DatabaseBytes,
			TrackedTablesBytes: report.TrackedTablesBytes,
			SiteTSDBUsage: internalclient.SiteTSDBUsage{
				SiteID: siteID,
			},
		}
		for _, item := range report.Sites {
			if item.SiteID == siteID {
				siteTSDB.SiteTSDBUsage = item
				break
			}
		}
		out.TSDB = siteTSDB
	}

	return out, nil
}

func (s *IAMService) RestartRunner(ctx context.Context, siteID uuid.UUID) error {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !site.IsActive {
		return fmt.Errorf("%w: cannot restart tunnel for a disabled site", ErrConflict)
	}
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return errors.New("tunnel orchestrator is not configured for this site")
	}
	_, err := client.DoJSON(ctx, http.MethodPost, "/runners/"+siteID.String()+"/restart", nil, nil)
	return err
}

func (s *IAMService) InternalRunnerAuth(ctx context.Context, scopeID uuid.UUID) (*internalclient.RunnerAuthResponse, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", scopeID).Scan(ctx); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		// Resolve as sub-site portal and request its dedicated policy-bound token from the parent site's runner.
		portal := new(models.SitePortal)
		if pErr := s.db.NewSelect().Model(portal).Where("id = ?", scopeID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		if !portal.IsActive {
			return nil, ErrForbidden
		}
		if pErr := s.db.NewSelect().Model(site).Where("id = ?", portal.SiteID).Scan(ctx); pErr != nil {
			if errors.Is(pErr, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, pErr
		}
		client := s.tunnelClientForSite(ctx, site)
		if client == nil || client.BaseURL == "" {
			return nil, ErrNotFound
		}
		var resp internalclient.RunnerAuthResponse
		code, err := client.DoJSON(ctx, http.MethodGet, "/runners/"+site.ID.String()+"/tokens/"+portal.ID.String(), nil, &resp)
		if err != nil {
			if code == http.StatusNotFound {
				return nil, ErrNotFound
			}
			return nil, err
		}
		resp.SiteID = portal.ID
		return &resp, nil
	}
	client := s.tunnelClientForSite(ctx, site)
	if client == nil || client.BaseURL == "" {
		return nil, ErrNotFound
	}
	var resp internalclient.RunnerAuthResponse
	code, err := client.DoJSON(ctx, http.MethodGet, "/runners/"+site.ID.String()+"/token", nil, &resp)
	if err != nil {
		if code == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &resp, nil
}

func (s *IAMService) InternalDrainSite(ctx context.Context, siteID uuid.UUID) {
	drainCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for name, client := range map[string]*internalclient.HTTPClient{
		"webview-engine": s.webview,
		"webvnc-proxy":   s.webvnc,
	} {
		if client == nil || client.BaseURL == "" {
			continue
		}
		if _, err := client.DoJSON(drainCtx, http.MethodPost, "/internal/sites/"+siteID.String()+"/drain", nil, nil); err != nil {
			slog.Debug("main_drain_downstream_failed", "target", name, "site_id", siteID, "error", err)
		}
	}
}

func targetLanSubnetsForSite(site *models.Site) []string {
	if site.VPNMode == models.VPNModeManaged && len(site.WireguardMeta.LanSubnets) == 1 {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(site.WireguardMeta.LanSubnets[0])); err == nil && pfx.Addr().Is4() && pfx.Bits() == 16 {
			if restricted, err := wireguard.TargetDeviceSubnets(pfx); err == nil {
				return restricted
			}
		}
	}
	return site.WireguardMeta.LanSubnets
}

func (s *IAMService) InternalAuthz(ctx context.Context, siteID, userID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil || u.Status != models.UserStatusActive {
		return &internalclient.SiteAuthzResponse{Allowed: false}, nil
	}
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s.portalAuthz(ctx, siteID, u)
		}
		return nil, err
	}
	s.hydrateSiteRuntime(ctx, site)

	role := ""
	allowed := false
	if u.IsPlatformAdmin {
		role = models.RoleSiteOperator
		allowed = true
	} else {
		m := new(models.SiteMembership)
		if err := s.db.NewSelect().Model(m).Where("site_id = ? AND user_id = ?", siteID, userID).Scan(ctx); err == nil {
			role = m.Role
			allowed = true
		}
	}

	var managedEndpoints []string
	if site.VPNMode == models.VPNModeManaged {
		var assignedIPs []string
		if err := s.db.NewSelect().
			Table("site_vpn_peers").
			Column("assigned_ip").
			Where("site_id = ? AND is_system = FALSE AND is_enabled = TRUE AND peer_type IN (?)",
				site.ID, bun.List([]string{wireguard.PeerTypeSite, wireguard.PeerTypeManagement})).
			Order("assigned_ip ASC").
			Scan(ctx, &assignedIPs); err != nil {
			return nil, err
		}
		managedEndpoints = make([]string, 0, len(assignedIPs))
		for _, raw := range assignedIPs {
			ipStr := strings.TrimSpace(raw)
			if i := strings.IndexByte(ipStr, '/'); i >= 0 {
				ipStr = ipStr[:i]
			}
			if addr, err := netip.ParseAddr(ipStr); err == nil {
				bits := 32
				if addr.Is6() {
					bits = 128
				}
				managedEndpoints = append(managedEndpoints, netip.PrefixFrom(addr, bits).String())
			}
		}
	}

	return &internalclient.SiteAuthzResponse{
		Allowed:          allowed,
		ScopeType:        "SITE",
		SiteID:           site.ID,
		TransportID:      site.ID,
		DisplayName:      site.Name,
		Role:             role,
		IsPlatformAdmin:  u.IsPlatformAdmin,
		IsActive:         site.IsActive,
		Status:           site.Status,
		VncEnabled:       site.VncEnabled,
		WebviewEnabled:   site.WebviewEnabled,
		VPNMode:          site.VPNMode,
		LanSubnets:       targetLanSubnetsForSite(site),
		ManagedEndpoints: managedEndpoints,
		Limits:           site.Limits,
	}, nil
}

func (s *IAMService) InternalRuntimeStates(ctx context.Context) ([]internalclient.SiteRuntimeState, error) {
	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Scan(ctx); err != nil {
		return nil, err
	}
	ptrs := make([]*models.Site, len(sites))
	for i := range sites {
		ptrs[i] = &sites[i]
	}
	s.hydrateSitesRuntime(ctx, ptrs)

	out := make([]internalclient.SiteRuntimeState, len(sites))
	for i, site := range sites {
		sCopy := site
		out[i] = internalclient.SiteRuntimeState{
			SiteID:         site.ID,
			Name:           site.Name,
			IsActive:       site.IsActive,
			Status:         site.Status,
			VncEnabled:     site.VncEnabled,
			WebviewEnabled: site.WebviewEnabled,
			LanSubnets:     targetLanSubnetsForSite(&sCopy),
			Limits:         site.Limits,
		}
	}
	return out, nil
}

// InternalUserWebviewSites returns all site IDs the active user may view WebView/Alarms for.
func (s *IAMService) InternalUserWebviewSites(ctx context.Context, userID uuid.UUID) (*internalclient.UserSitesResponse, error) {
	u, err := s.GetUser(ctx, userID)
	if err != nil || u.Status != models.UserStatusActive {
		return &internalclient.UserSitesResponse{Active: false, SiteIDs: []uuid.UUID{}}, nil
	}
	var ids []uuid.UUID
	if u.IsPlatformAdmin {
		if err := s.db.NewSelect().
			Table("sites").
			Column("id").
			Where("webview_enabled = TRUE").
			Scan(ctx, &ids); err != nil {
			return nil, err
		}
	} else {
		if err := s.db.NewSelect().
			TableExpr("site_memberships AS sm").
			Join("JOIN sites AS s ON s.id = sm.site_id").
			Column("s.id").
			Where("sm.user_id = ? AND s.webview_enabled = TRUE", userID).
			Scan(ctx, &ids); err != nil {
			return nil, err
		}
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}

	var portalScopes []internalclient.UserPortalScope
	if !u.IsPlatformAdmin {
		parentSiteSet := make(map[uuid.UUID]struct{}, len(ids))
		for _, id := range ids {
			parentSiteSet[id] = struct{}{}
		}
		var pms []models.SitePortalMember
		if err := s.db.NewSelect().Model(&pms).
			Relation("Portal").
			Relation("Portal.Site").
			Where("spm.user_id = ?", userID).
			Scan(ctx); err != nil {
			return nil, err
		}
		for _, pm := range pms {
			if pm.Portal == nil || pm.Portal.Site == nil {
				continue
			}
			p := pm.Portal
			parent := p.Site
			if _, covered := parentSiteSet[parent.ID]; covered {
				continue
			}
			if !parent.IsActive || !p.IsActive || !parent.WebviewEnabled {
				continue
			}
			caps := normalizePortalCapabilities(p.Capabilities, parent)
			if !caps.Webview.Enabled {
				continue
			}
			_, cidrs, _ := s.loadPortalEndpoints(ctx, p.ID)
			portalScopes = append(portalScopes, internalclient.UserPortalScope{
				PortalID:             p.ID,
				SiteID:               parent.ID,
				DisplayName:          p.Name,
				WebviewEnabled:       caps.Webview.Enabled,
				AlarmsEnabled:        caps.Alarms.Enabled,
				AllowAcknowledge:     caps.Alarms.AllowAcknowledge,
				HideOperatorIdentity: caps.Alarms.HideOperatorIdentity,
				AllowedEndpoints:     cidrs,
			})
		}
	}

	return &internalclient.UserSitesResponse{
		Active:          true,
		IsPlatformAdmin: u.IsPlatformAdmin,
		SiteIDs:         ids,
		PortalScopes:    portalScopes,
	}, nil
}

func (s *IAMService) InternalDesiredRunnersForNode(ctx context.Context, nodeName string) ([]internalclient.DesiredRunnerSpec, error) {
	node := new(models.VPNNode)
	if err := s.db.NewSelect().Model(node).Where("name = ?", strings.TrimSpace(nodeName)).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !node.EnableTunnels {
		return []internalclient.DesiredRunnerSpec{}, nil
	}

	var sites []models.Site
	if err := s.db.NewSelect().Model(&sites).Where("tunnel_node_id = ?", node.ID).Scan(ctx); err != nil {
		return nil, err
	}
	siteIDs := make([]uuid.UUID, len(sites))
	for i, site := range sites {
		siteIDs[i] = site.ID
	}
	portalsBySite, err := s.activePortalCIDRsBySite(ctx, siteIDs)
	if err != nil {
		return nil, err // an empty fingerprint would make the node re-push every runner's tokens
	}
	out := make([]internalclient.DesiredRunnerSpec, len(sites))
	for i, site := range sites {
		desired := "STOPPED"
		if site.IsActive {
			desired = "RUNNING"
		}
		tokensFP := internalclient.ComputeTokensFingerprint(siteTokenPolicies(&sites[i], portalsBySite[site.ID]))
		out[i] = internalclient.DesiredRunnerSpec{
			SiteID:            site.ID,
			DesiredState:      desired,
			ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
			TokensFingerprint: tokensFP,
			GRPCPort:          site.TunnelGRPCPort,
		}
	}
	return out, nil
}

func (s *IAMService) InternalRunnerConf(ctx context.Context, siteID uuid.UUID) (*internalclient.RunnerConfResponse, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	plain, err := s.wgCipher.Decrypt(site.WireguardConfEncrypted)
	if err != nil {
		return nil, err
	}
	tokens, tokensFP, err := s.buildSiteTokenPolicies(ctx, site)
	if err != nil {
		slog.Warn("internal_runner_conf_build_tokens_failed", "site_id", site.ID, "error", err)
	}
	desiredState := "RUNNING"
	if !site.IsActive {
		desiredState = "STOPPED"
	}
	return &internalclient.RunnerConfResponse{
		SiteID:            site.ID,
		Conf:              string(plain),
		ConfFingerprint:   site.WireguardMeta.ConfFingerprint,
		TokensFingerprint: tokensFP,
		Tokens:            tokens,
		DesiredState:      desiredState,
		GRPCPort:          site.TunnelGRPCPort,
	}, nil
}

func sanitizeSlug(in string) string {
	s := strings.ToLower(strings.TrimSpace(in))
	s = slugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}
