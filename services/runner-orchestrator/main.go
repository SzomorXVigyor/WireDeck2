package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wiredeck/pkg/api"
	wcrypto "wiredeck/pkg/crypto"
	"wiredeck/pkg/db"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/k8s"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/valkey"
	"wiredeck/services/runner-orchestrator/internal/backend"
	"wiredeck/services/runner-orchestrator/internal/httpapi"
	"wiredeck/services/runner-orchestrator/internal/orchestrator"
	"wiredeck/services/runner-orchestrator/internal/vpnbackend"
	"wiredeck/services/runner-orchestrator/migrations"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "run /readyz probe and exit")
	flag.Parse()

	internalAddr := getEnv("INTERNAL_ADDR", ":8081")
	if *healthcheck {
		os.Exit(telemetry.RunHealthcheck("http://127.0.0.1:8082/readyz"))
	}

	telemetry.SetupLogger("runner-orchestrator", getEnv("LOG_LEVEL", "INFO"))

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

	tokenCipher, err := wcrypto.NewCipherFromBase64(mustEnv("RUNNER_TOKEN_ENCRYPTION_KEY"))
	if err != nil {
		slog.Error("token_cipher_init_failed", "error", err)
		os.Exit(1)
	}
	nodeCipher := tokenCipher
	if nodeKey := strings.TrimSpace(os.Getenv("NODE_ENCRYPTION_KEY")); nodeKey != "" {
		nodeCipher, err = wcrypto.NewCipherFromBase64(nodeKey)
		if err != nil {
			slog.Error("node_cipher_init_failed", "error", err)
			os.Exit(1)
		}
	}

	enableTunnels := parseBool(firstNonEmpty(os.Getenv("ENABLE_TUNNELS"), os.Getenv("ENABLE_RUNNERS")), true)
	enableVPNServers := parseBool(os.Getenv("ENABLE_VPN_SERVERS"), true)

	runnerNetwork := getEnv("RUNNER_NETWORK", "wiredeck-runners")
	vpnNetwork := getEnv("VPN_NETWORK", runnerNetwork)
	nodeBindIP := strings.TrimSpace(os.Getenv("NODE_BIND_IP"))
	vpnBindIP := strings.TrimSpace(os.Getenv("VPN_BIND_IP"))
	tunnelPublishPorts := parseBool(os.Getenv("TUNNEL_PUBLISH_PORTS"), false)

	nodeName := getEnv("NODE_NAME", "main-node")

	var dockerBackend *backend.DockerBackend
	var runnerImage string
	if enableTunnels {
		dockerBackend, err = backend.NewDockerBackend(backend.DockerConfig{
			NetworkName:  runnerNetwork,
			NodeName:     nodeName,
			PublishPorts: tunnelPublishPorts,
			BindIP:       nodeBindIP,
		})
		if err != nil {
			slog.Error("docker_backend_init_failed", "error", err)
			os.Exit(1)
		}
		defer dockerBackend.Close()

		runnerImage = mustEnv("RUNNER_IMAGE")
		pullCtx, pullCancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := dockerBackend.EnsureImage(pullCtx, runnerImage); err != nil {
			slog.Warn("startup_runner_image_pull_failed", "image", runnerImage, "error", err)
		}
		pullCancel()
	}

	var dockerVPNBackend *vpnbackend.DockerVPNBackend
	wgAgentImage := firstNonEmpty(os.Getenv("WIREGATE_IMAGE"), os.Getenv("WG_AGENT_IMAGE"))
	if enableVPNServers && wgAgentImage != "" {
		dockerVPNBackend, err = vpnbackend.NewDockerVPNBackend(vpnbackend.DockerConfig{
			NetworkName: vpnNetwork,
			NodeName:    nodeName,
			BindIP:      vpnBindIP,
		})
		if err != nil {
			slog.Error("docker_vpn_backend_init_failed", "error", err)
			os.Exit(1)
		}
		defer dockerVPNBackend.Close()

		pullCtx, pullCancel := context.WithTimeout(ctx, 2*time.Minute)
		if err := dockerVPNBackend.EnsureImage(pullCtx, wgAgentImage); err != nil {
			slog.Warn("startup_wg_agent_image_pull_failed", "image", wgAgentImage, "error", err)
		}
		pullCancel()
	} else if enableVPNServers {
		slog.Warn("vpn_servers_enabled_without_wg_agent_image")
		enableVPNServers = false
	}

	internalToken := mustEnv("INTERNAL_API_TOKEN")
	mainServerURL := firstNonEmpty(os.Getenv("MAIN_SERVER_URL"), os.Getenv("CORE_IAM_INTERNAL_URL"))
	nodeLabel := getEnv("NODE_LABEL", "local")
	nodeAccessHost := firstNonEmpty(os.Getenv("NODE_ACCESS_HOST"), nodeBindIP, "runner-orchestrator-ctrl")
	defaultAPIURL := "http://" + nodeAccessHost + ":8081"
	vpnPortMin := parseInt(firstNonEmpty(os.Getenv("VPN_PORT_MIN"), os.Getenv("NODE_PORT_MIN"), "51820"), 51820)
	vpnPortMax := parseInt(firstNonEmpty(os.Getenv("VPN_PORT_MAX"), os.Getenv("NODE_PORT_MAX"), "52820"), 52820)
	tunnelPortMin := parseInt(getEnv("TUNNEL_PORT_MIN", "19000"), 19000)
	tunnelPortMax := parseInt(getEnv("TUNNEL_PORT_MAX", "19999"), 19999)

	orchSvc := orchestrator.NewService(
		dbBundle.Bun,
		vkClient,
		dockerBackend,
		dockerVPNBackend,
		orchestrator.Config{
			RunnerImage:        runnerImage,
			EnableTunnels:      enableTunnels,
			EnableVPNServers:   enableVPNServers,
			WGAgentImage:       wgAgentImage,
			NodeName:           nodeName,
			NodeLabel:          nodeLabel,
			NodeAccessHost:     nodeAccessHost,
			NodePublicHost:     getEnv("NODE_PUBLIC_HOST", "localhost"),
			NodeAPIURL:         getEnv("NODE_API_URL", defaultAPIURL),
			NodePortMin:        vpnPortMin,
			NodePortMax:        vpnPortMax,
			TunnelPortMin:      tunnelPortMin,
			TunnelPortMax:      tunnelPortMax,
			TunnelPublishPorts: tunnelPublishPorts,
		},
		tokenCipher,
		nodeCipher,
		internalclient.NewHTTPClient(mainServerURL, internalToken, 15*time.Second),
		internalclient.NewHTTPClient(os.Getenv("WEBVIEW_INTERNAL_URL"), internalToken, 10*time.Second),
		internalclient.NewHTTPClient(os.Getenv("WEBVNC_INTERNAL_URL"), internalToken, 10*time.Second),
	)
	defer orchSvc.Close()

	reconcileInterval := parseDuration(getEnv("RECONCILE_INTERVAL", "60s"), 60*time.Second)
	healthInterval := parseDuration(getEnv("HEALTH_INTERVAL", "30s"), 30*time.Second)

	var leader k8s.LeaderElector = k8s.NoopLeader{}

	// Reconciliation loop: runs immediately on boot.
	// Registers node with Main Server, then syncs/reconciles enabled capabilities.
	go leader.RunAsLeader(ctx, "runner-orchestrator-reconcile", func(lctx context.Context) {
		runReconcile := func() {
			orchSvc.SendNodeHeartbeat(lctx)
			if enableVPNServers {
				orchSvc.SyncVPNFromMainOnce(lctx)
				orchSvc.ReconcileVPNLocalOnce(lctx)
			}
			if enableTunnels {
				orchSvc.ReconcileOnce(lctx)
			}
		}
		runReconcile()
		if enableVPNServers {
			orchSvc.CheckVPNHealthOnce(lctx)
		}
		if enableTunnels {
			orchSvc.CheckHealthOnce(lctx)
		}
		ticker := time.NewTicker(reconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-lctx.Done():
				return
			case <-ticker.C:
				runReconcile()
			}
		}
	})

	// Health, peer telemetry & heartbeat loop
	go leader.RunAsLeader(ctx, "runner-orchestrator-health", func(lctx context.Context) {
		ticker := time.NewTicker(healthInterval)
		defer ticker.Stop()
		for {
			select {
			case <-lctx.Done():
				return
			case <-ticker.C:
				orchSvc.SendNodeHeartbeat(lctx)
				if enableVPNServers {
					orchSvc.CheckVPNHealthOnce(lctx)
				}
				if enableTunnels {
					orchSvc.CheckHealthOnce(lctx)
				}
			}
		}
	})

	readyCheck := func(rctx context.Context) error {
		if err := dbBundle.Pool.Ping(rctx); err != nil {
			return err
		}
		if vkClient != nil {
			return vkClient.Ping(rctx)
		}
		return nil
	}

	// Bind internal API on configured BIND_SUBNET interface (or all interfaces inside container)
	lis, err := api.ListenOnSubnet(internalAddr, os.Getenv("BIND_SUBNET"))
	if err != nil {
		slog.Error("bind_control_subnet_failed", "error", err)
		os.Exit(1)
	}

	router := httpapi.NewRouter(orchSvc, internalToken, readyCheck)
	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	probeMux := http.NewServeMux()
	probeMux.HandleFunc("/readyz", telemetry.ReadyzHandler(readyCheck))
	probeSrv := &http.Server{
		Addr:              "127.0.0.1:8082",
		Handler:           probeMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() { _ = probeSrv.ListenAndServe() }()

	go func() {
		slog.Info("orchestrator_listening",
			"addr", lis.Addr().String(),
			"node_name", nodeName,
			"node_label", nodeLabel,
			"node_access_host", nodeAccessHost,
			"enable_tunnels", enableTunnels,
			"enable_vpn_servers", enableVPNServers,
		)
		if err := srv.Serve(lis); err != nil && err != http.ErrServerClosed {
			slog.Error("server_error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("shutting_down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	_ = probeSrv.Shutdown(shutCtx)
	slog.Info("stopped_cleanly")
}

func getEnv(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mustEnv(k string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		slog.Error("missing_required_env", "key", k)
		os.Exit(1)
	}
	return v
}

func parseDuration(raw string, fallback time.Duration) time.Duration {
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	return fallback
}

func parseInt(raw string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
		return n
	}
	return fallback
}

func parseBool(raw string, fallback bool) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return fallback
	}
	return s == "true" || s == "1" || s == "yes"
}
