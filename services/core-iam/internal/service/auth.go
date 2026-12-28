package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/mailgopher"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/password"
)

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

// revokeRefreshChainOnReuse revokes only the live descendant(s) reachable from rt along replaced_by_id,
// confining rotation-reuse revocation to the compromised session chain without affecting other devices.
func (s *IAMService) revokeRefreshChainOnReuse(ctx context.Context, rt *models.RefreshToken) {
	now := time.Now().UTC()
	base := s.db.NewSelect().
		Model((*models.RefreshToken)(nil)).
		Column("id", "replaced_by_id").
		Where("id = ?", rt.ID)

	step := s.db.NewSelect().
		Model((*models.RefreshToken)(nil)).
		Column("rt.id", "rt.replaced_by_id").
		Join("INNER JOIN chain AS c ON rt.id = c.replaced_by_id")

	chainIDs := s.db.NewSelect().
		Table("chain").
		Column("id")

	res, err := s.db.NewUpdate().
		WithRecursive("chain", base.Union(step)).
		Model((*models.RefreshToken)(nil)).
		Set("revoked_at = ?", now).
		Where("id IN (?)", chainIDs).
		Where("revoked_at IS NULL").
		Exec(ctx)
	if err != nil {
		slog.Error("refresh_token_reuse_revoke_failed", "user_id", rt.UserID, "token_id", rt.ID, "error", err)
		return
	}
	n, _ := res.RowsAffected()
	if n > 0 || rt.ReplacedByID != nil {
		slog.Warn("refresh_token_reuse_detected", "user_id", rt.UserID, "token_id", rt.ID, "chain_revoked", n)
	}
}

func (s *IAMService) Refresh(ctx context.Context, rawRefresh string) (*AuthResult, error) {
	if rawRefresh == "" || s.db == nil {
		return nil, ErrInvalidToken
	}
	hash := wcrypto.HashToken(rawRefresh)
	rt := new(models.RefreshToken)
	err := s.db.NewSelect().Model(rt).Where("token_hash = ?", hash).Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}

	now := time.Now().UTC()
	// Reuse of an already-rotated refresh token revokes only that session's rotation chain.
	if rt.ReplacedByID != nil {
		s.revokeRefreshChainOnReuse(ctx, rt)
		return nil, ErrInvalidToken
	}
	// A token revoked without rotation (logout, password change, or prior revocation) is simply dead;
	// do not let a stale browser cookie invalidate active sessions on other devices.
	if rt.RevokedAt != nil || now.After(rt.ExpiresAt) {
		return nil, ErrInvalidToken
	}

	u := new(models.User)
	if err := s.db.NewSelect().Model(u).Where("id = ?", rt.UserID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvalidToken
		}
		return nil, err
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
	if rawRefresh == "" || s.db == nil {
		return nil
	}
	now := time.Now().UTC()
	_, err := s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
		Set("revoked_at = ?", now).
		Where("token_hash = ? AND revoked_at IS NULL", wcrypto.HashToken(rawRefresh)).
		Exec(ctx)
	return err
}

// LogoutAll revokes every active refresh token of userID across all devices and
// disconnects live downstream WebView/WebVNC sessions.
func (s *IAMService) LogoutAll(ctx context.Context, userID uuid.UUID) error {
	if s.db != nil {
		now := time.Now().UTC()
		if _, err := s.db.NewUpdate().Model((*models.RefreshToken)(nil)).
			Set("revoked_at = ?", now).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Exec(ctx); err != nil {
			return err
		}
	}
	s.notifyWebviewUserRevoked(ctx, userID)
	return nil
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
