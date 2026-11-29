package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/vpnagent"
	"wiredeck/services/wg-agent/internal/wgmanager"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "run /healthz probe and exit")
	flag.Parse()

	if *healthcheck {
		os.Exit(telemetry.RunHealthcheck("http://127.0.0.1:9101/healthz"))
	}

	telemetry.SetupLogger("wg-agent", getEnv("LOG_LEVEL", "INFO"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	agentPort := parseInt(getEnv("WG_AGENT_PORT", "9100"), 9100)
	wgIface := getEnv("WG_INTERFACE", "wg0")
	ethIface := getEnv("WG_CONTROL_IFACE", "eth0")
	authToken := strings.TrimSpace(os.Getenv("VPN_AGENT_AUTH_TOKEN"))
	if authToken == "" {
		slog.Error("missing_required_env", "key", "VPN_AGENT_AUTH_TOKEN")
		os.Exit(1)
	}

	mgr := wgmanager.NewManager(wgmanager.OSRunner{}, wgIface, ethIface, agentPort)
	if orchIP := strings.TrimSpace(os.Getenv("WG_ORCHESTRATOR_IP")); orchIP != "" {
		mgr.SetOrchestratorIP(orchIP)
	}
	if err := mgr.ApplyBootstrapFirewall(ctx); err != nil {
		slog.Error("wg_agent_bootstrap_firewall_failed", "error", err)
		os.Exit(1)
	}

	r := chi.NewRouter()
	r.Use(telemetry.RequestLogger)
	r.Get("/healthz", telemetry.HealthzHandler)

	const maxAgentBodyBytes = 1 << 20 // 1 MiB

	r.Route("/v1", func(ar chi.Router) {
		ar.Use(auth.RequireInternalToken(authToken))

		ar.Post("/configure", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxAgentBodyBytes)
			var req vpnagent.ConfigureServerRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			resp, err := mgr.ConfigureServer(r.Context(), req)
			if err != nil {
				if api.IsValidationError(err) {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				slog.Error("wg_configure_failed", "error", err)
				http.Error(w, "failed to configure wireguard server", http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, resp)
		})

		ar.Post("/peers", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxAgentBodyBytes)
			var req vpnagent.UpsertPeerRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if err := mgr.UpsertPeer(r.Context(), req); err != nil {
				if api.IsValidationError(err) {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				slog.Error("wg_upsert_peer_failed", "error", err)
				http.Error(w, "failed to update peer", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Delete("/peers", func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxAgentBodyBytes)
			var req struct {
				PublicKey string `json:"publicKey"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if err := mgr.RemovePeer(r.Context(), req.PublicKey); err != nil {
				if api.IsValidationError(err) {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				slog.Error("wg_remove_peer_failed", "error", err)
				http.Error(w, "failed to remove peer", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Get("/status", func(w http.ResponseWriter, r *http.Request) {
			st, err := mgr.GetStatus(r.Context())
			if err != nil {
				slog.Warn("wg_status_failed", "error", err)
				http.Error(w, "failed to inspect wireguard status", http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, st)
		})
	})

	// Bind control API strictly to eth0 IPv4 so VPN peers on wg0 can NEVER reach :9100
	bindAddr, err := resolveInterfaceBindAddr(ethIface, agentPort)
	if err != nil {
		slog.Error("resolve_control_bind_failed", "iface", ethIface, "error", err)
		os.Exit(1)
	}
	lis, err := net.Listen("tcp4", bindAddr)
	if err != nil {
		slog.Error("listen_control_failed", "addr", bindAddr, "error", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Localhost-only healthcheck probe
	probeMux := http.NewServeMux()
	probeMux.HandleFunc("/healthz", telemetry.HealthzHandler)
	probeSrv := &http.Server{
		Addr:              "127.0.0.1:9101",
		Handler:           probeMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() { _ = probeSrv.ListenAndServe() }()

	go func() {
		slog.Info("wg_agent_listening", "addr", lis.Addr().String(), "wg_iface", wgIface, "control_iface", ethIface)
		if err := srv.Serve(lis); err != nil && err != http.ErrServerClosed {
			slog.Error("wg_agent_server_error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	slog.Info("wg_agent_shutting_down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	_ = probeSrv.Shutdown(shutCtx)
	mgr.Teardown(shutCtx)
	slog.Info("wg_agent_stopped")
}

func resolveInterfaceBindAddr(ifaceName string, port int) (string, error) {
	ifi, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return "", fmt.Errorf("lookup interface %s: %w", ifaceName, err)
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		return "", fmt.Errorf("list addrs on %s: %w", ifaceName, err)
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
			return fmt.Sprintf("%s:%d", ipnet.IP.To4().String(), port), nil
		}
	}
	return "", fmt.Errorf("no IPv4 address found on interface %s", ifaceName)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func getEnv(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func parseInt(raw string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
		return n
	}
	return fallback
}
