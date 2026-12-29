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

	"wiredeck/pkg/env"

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

	internalAddr := env.Get("INTERNAL_ADDR", ":8081")
	if *healthcheck {
		os.Exit(telemetry.RunHealthcheck(telemetry.ReadyzURL("127.0.0.1", internalAddr)))
	}

	telemetry.SetupLogger("core-iam", env.Get("LOG_LEVEL", "INFO"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbBundle, err := db.Connect(ctx, env.Must("DATABASE_URL"))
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

	accessTTL := env.Duration("ACCESS_TOKEN_TTL", 15*time.Minute)
	refreshTTL := env.Duration("REFRESH_TOKEN_TTL", 30*24*time.Hour)
	inviteTTL := env.Duration("INVITE_TOKEN_TTL", 48*time.Hour)
	inviteRetentionTTL := env.Duration("INVITE_RETENTION_TTL", 168*time.Hour)
	invitePurgeInterval := env.Duration("INVITE_PURGE_INTERVAL", 15*time.Minute)

	signer, err := auth.NewSignerFromBase64PEM(env.Must("JWT_PRIVATE_KEY_B64"), env.Get("JWT_KEY_ID", "v1"), accessTTL)
	if err != nil {
		slog.Error("jwt_signer_init_failed", "error", err)
		os.Exit(1)
	}
	verifier := auth.NewLocalVerifier(env.Get("JWT_KEY_ID", "v1"), signer.PublicKey())

	wgCipher, err := wcrypto.NewCipherFromBase64(env.Must("WG_CONF_ENCRYPTION_KEY"))
	if err != nil {
		slog.Error("wg_cipher_init_failed", "error", err)
		os.Exit(1)
	}

	reservedCIDRs, err := wireguard.ParseReservedCIDRs(env.Get("RESERVED_CIDRS", "172.30.248.0/24,172.30.252.0/22"))
	if err != nil {
		slog.Error("parse_reserved_cidrs_failed", "error", err)
		os.Exit(1)
	}

	internalToken := env.Must("INTERNAL_API_TOKEN")
	iamSvc := service.NewIAMService(
		dbBundle.Bun,
		service.Config{
			PublicBaseURL:       env.Get("PUBLIC_BASE_URL", "http://localhost:5173"),
			RefreshTTL:          refreshTTL,
			InviteTTL:           inviteTTL,
			InviteRetentionTTL:  inviteRetentionTTL,
			ReservedCIDRs:       reservedCIDRs,
			SkipDNSCheck:        env.Bool("SKIP_WG_DNS_CHECK", false),
			InitAdminEmail:      os.Getenv("INIT_ADMIN_EMAIL"),
			InitAdminPass:       os.Getenv("INIT_ADMIN_PASSWORD"),
			PrivacyPolicyURL:    os.Getenv("PRIVACY_POLICY_URL"),
			TermsOfServiceURL:   os.Getenv("TERMS_OF_SERVICE_URL"),
			LegalDocsInlineView: env.Bool("LEGAL_DOCS_INLINE_VIEW", false),
			SupportEmail:        os.Getenv("SUPPORT_EMAIL"),
			AppEnv:              env.Get("APP_ENV", "production"),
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
			if scrubbed, err := iamSvc.ProcessPendingEmailScrubs(pctx); err != nil {
				slog.Warn("pending_email_scrub_retry_failed", "error", err)
			} else if scrubbed > 0 {
				slog.Info("pending_email_scrub_retry_completed", "scrubbed", scrubbed)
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
	publicAddr := env.Get("PUBLIC_ADDR", ":8080")
	publicSrv := &http.Server{
		Addr: publicAddr,
		Handler: httpapi.NewPublicRouter(iamSvc, verifier, httpapi.PublicRouterOptions{
			EnableDocs:   env.Bool("ENABLE_OPENAPI_DOCS", false),
			CookieSecure: !strings.EqualFold(env.Get("COOKIE_SECURE", "true"), "false"),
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
