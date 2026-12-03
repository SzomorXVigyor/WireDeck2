package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wiredeck/pkg/auth"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/db"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/mailgopher"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/httpapi"
	"wiredeck/services/core-iam/internal/service"
	"wiredeck/services/core-iam/migrations"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "run /readyz probe and exit")
	flag.Parse()

	internalAddr := getEnv("INTERNAL_ADDR", ":8081")
	if *healthcheck {
		os.Exit(telemetry.RunHealthcheck("http://127.0.0.1" + normalizePort(internalAddr) + "/readyz"))
	}

	telemetry.SetupLogger("core-iam", getEnv("LOG_LEVEL", "INFO"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbBundle, err := db.Connect(ctx, mustEnv("DATABASE_URL"))
	if err != nil {
		slog.Error("database_connect_failed", "error", err)
		os.Exit(1)
	}
	defer dbBundle.Close()

	if err := dbBundle.RunMigrations(ctx, migrations.FS, "."); err != nil {
		slog.Error("database_migrations_failed", "error", err)
		os.Exit(1)
	}

	// Valkey is optional; when configured it backs shared rate limits and cache invalidation.
	var vkClient *valkey.Client
	if vkAddr := strings.TrimSpace(os.Getenv("VALKEY_ADDR")); vkAddr != "" {
		vkClient, err = valkey.Connect(ctx, vkAddr, os.Getenv("VALKEY_PASSWORD"))
		if err != nil {
			slog.Error("valkey_connect_failed", "addr", vkAddr, "error", err)
			os.Exit(1)
		}
		defer vkClient.Close()
		slog.Info("valkey_connected", "addr", vkAddr)
	}

	accessTTL := parseDuration(getEnv("ACCESS_TOKEN_TTL", "15m"), 15*time.Minute)
	refreshTTL := parseDuration(getEnv("REFRESH_TOKEN_TTL", "720h"), 30*24*time.Hour)
	inviteTTL := parseDuration(getEnv("INVITE_TOKEN_TTL", "48h"), 48*time.Hour)
	inviteRetentionTTL := parseDuration(getEnv("INVITE_RETENTION_TTL", "168h"), 168*time.Hour)
	invitePurgeInterval := parseDuration(getEnv("INVITE_PURGE_INTERVAL", "15m"), 15*time.Minute)

	signer, err := auth.NewSignerFromBase64PEM(mustEnv("JWT_PRIVATE_KEY_B64"), getEnv("JWT_KEY_ID", "v1"), accessTTL)
	if err != nil {
		slog.Error("jwt_signer_init_failed", "error", err)
		os.Exit(1)
	}
	verifier := auth.NewLocalVerifier(getEnv("JWT_KEY_ID", "v1"), signer.PublicKey())

	wgCipher, err := wcrypto.NewCipherFromBase64(mustEnv("WG_CONF_ENCRYPTION_KEY"))
	if err != nil {
		slog.Error("wg_cipher_init_failed", "error", err)
		os.Exit(1)
	}

	reservedCIDRs, err := wireguard.ParseReservedCIDRs(getEnv("RESERVED_CIDRS", "172.30.248.0/24,172.30.252.0/22"))
	if err != nil {
		slog.Error("parse_reserved_cidrs_failed", "error", err)
		os.Exit(1)
	}

	internalToken := mustEnv("INTERNAL_API_TOKEN")
	iamSvc := service.NewIAMService(
		dbBundle.Bun,
		service.Config{
			PublicBaseURL:       getEnv("PUBLIC_BASE_URL", "http://localhost:5173"),
			RefreshTTL:          refreshTTL,
			InviteTTL:           inviteTTL,
			InviteRetentionTTL:  inviteRetentionTTL,
			ReservedCIDRs:       reservedCIDRs,
			SkipDNSCheck:        isTruthy(os.Getenv("SKIP_WG_DNS_CHECK")),
			InitAdminEmail:      os.Getenv("INIT_ADMIN_EMAIL"),
			InitAdminPass:       os.Getenv("INIT_ADMIN_PASSWORD"),
			PrivacyPolicyURL:    os.Getenv("PRIVACY_POLICY_URL"),
			TermsOfServiceURL:   os.Getenv("TERMS_OF_SERVICE_URL"),
			LegalDocsInlineView: isTruthy(os.Getenv("LEGAL_DOCS_INLINE_VIEW")),
			SupportEmail:        os.Getenv("SUPPORT_EMAIL"),
			InternalAPIToken:    internalToken,
		},
		signer,
		wgCipher,
		mailgopher.NewClient(os.Getenv("MAILGOPHER_URL")),
		internalclient.NewHTTPClient(os.Getenv("WEBVIEW_INTERNAL_URL"), internalToken, 10*time.Second),
		internalclient.NewHTTPClient(os.Getenv("WEBVNC_INTERNAL_URL"), internalToken, 10*time.Second),
	)

	iamSvc.SetValkey(vkClient)

	// Seed the initial platform admin on a fresh database when INIT_ADMIN_* vars are provided.
	if err := iamSvc.BootstrapAdmin(ctx); err != nil {
		slog.Error("bootstrap_admin_failed", "error", err)
		os.Exit(1)
	}

	// Periodically reap expired invites past retention and expired refresh/user tokens.
	go func() {
		runPurge := func() {
			pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if n, err := iamSvc.PurgeExpiredInvites(pctx); err != nil {
				slog.Warn("expired_invite_purge_failed", "error", err)
			} else if n > 0 {
				slog.Info("expired_invite_purge_completed", "purged", n)
			}
			if rtN, utN, err := iamSvc.PurgeExpiredTokens(pctx); err != nil {
				slog.Warn("expired_token_purge_failed", "error", err)
			} else if rtN > 0 || utN > 0 {
				slog.Info("expired_token_purge_completed", "refresh_tokens", rtN, "user_tokens", utN)
			}
		}
		runPurge()
		ticker := time.NewTicker(invitePurgeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runPurge()
			}
		}
	}()

	readyCheck := func(rctx context.Context) error {
		if err := dbBundle.Pool.Ping(rctx); err != nil {
			return err
		}
		if vkClient != nil {
			return vkClient.Ping(rctx)
		}
		return nil
	}

	// Dual-port split: public (:8080) serves browser/API traffic; internal (:8081) serves peer services and /readyz.
	publicAddr := getEnv("PUBLIC_ADDR", ":8080")
	publicSrv := &http.Server{
		Addr: publicAddr,
		Handler: httpapi.NewPublicRouter(iamSvc, verifier, httpapi.PublicRouterOptions{
			EnableDocs:   isTruthy(os.Getenv("ENABLE_OPENAPI_DOCS")),
			CookieSecure: !strings.EqualFold(getEnv("COOKIE_SECURE", "true"), "false"),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	internalSrv := &http.Server{
		Addr:              internalAddr,
		Handler:           httpapi.NewInternalRouter(iamSvc, internalToken, readyCheck),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		slog.Info("public_server_listening", "addr", publicAddr)
		if err := publicSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("public_server_error", "error", err)
			stop()
		}
	}()

	go func() {
		slog.Info("internal_server_listening", "addr", internalAddr)
		if err := internalSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("internal_server_error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting_down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = publicSrv.Shutdown(shutCtx)
	_ = internalSrv.Shutdown(shutCtx)
	slog.Info("stopped_cleanly")
}

func getEnv(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func mustEnv(k string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		slog.Error("missing_required_env", "key", k)
		os.Exit(1)
	}
	return v
}

func isTruthy(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return s == "true" || s == "1" || s == "yes"
}

// parseDuration extends time.ParseDuration with an "<N>d" day suffix (for example "30d").
func parseDuration(raw string, fallback time.Duration) time.Duration {
	if strings.HasSuffix(raw, "d") {
		var days int
		if _, err := os.Stdout.Write(nil); err == nil {
			for _, ch := range strings.TrimSuffix(raw, "d") {
				if ch >= '0' && ch <= '9' {
					days = days*10 + int(ch-'0')
				}
			}
			if days > 0 {
				return time.Duration(days) * 24 * time.Hour
			}
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	return fallback
}

func normalizePort(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return addr
	}
	if idx := strings.LastIndex(addr, ":"); idx >= 0 {
		return addr[idx:]
	}
	return ":8081"
}
