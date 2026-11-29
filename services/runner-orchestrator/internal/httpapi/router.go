package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/telemetry"
	"wiredeck/services/runner-orchestrator/internal/orchestrator"
)

const (
	maxOrchestratorBodyBytes = 1 << 20 // 1 MiB
	dockerOpTimeout          = 45 * time.Second
)

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxOrchestratorBodyBytes)
	return json.NewDecoder(r.Body).Decode(dst)
}

func validateVPNServerPayload(req *internalclient.VPNServerConfPayload) error {
	if req.DesiredState == "STOPPED" {
		return nil
	}
	if req.ListenPort < 1 || req.ListenPort > 65535 {
		return fmt.Errorf("listenPort must be between 1 and 65535")
	}
	if req.MTU != 0 && (req.MTU < 1280 || req.MTU > 1420) {
		return fmt.Errorf("mtu must be between 1280 and 1420")
	}
	pfx, err := netip.ParsePrefix(strings.TrimSpace(req.SubnetCIDR))
	if err != nil || !pfx.Addr().Is4() || pfx.Bits() != 16 {
		return fmt.Errorf("subnetCidr must be a valid IPv4 /16 prefix")
	}
	masked := pfx.Masked()
	srvIP, err := netip.ParseAddr(strings.TrimSpace(req.ServerIP))
	if err != nil || !srvIP.Is4() || !masked.Contains(srvIP) {
		return fmt.Errorf("serverIp must be an IPv4 address inside %s", masked)
	}
	relayIP, err := netip.ParseAddr(strings.TrimSpace(req.SystemRelayIP))
	if err != nil || !relayIP.Is4() || !masked.Contains(relayIP) {
		return fmt.Errorf("systemRelayIp must be an IPv4 address inside %s", masked)
	}
	for _, p := range req.Peers {
		if strings.TrimSpace(p.PublicKey) == "" {
			return fmt.Errorf("peer publicKey is required")
		}
		if len(p.AllowedIPs) == 0 {
			return fmt.Errorf("peer allowedIps cannot be empty")
		}
		for _, rawCIDR := range p.AllowedIPs {
			cp, err := netip.ParsePrefix(strings.TrimSpace(rawCIDR))
			if err != nil || !cp.Addr().Is4() || cp.Bits() < masked.Bits() || !masked.Contains(cp.Masked().Addr()) {
				return fmt.Errorf("peer allowedIp %q must be an IPv4 prefix inside %s", rawCIDR, masked)
			}
		}
	}
	return nil
}

func detachedOpContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), dockerOpTimeout)
}

func internalErr(w http.ResponseWriter, op string, err error) {
	slog.Error("orchestrator_http_error", "op", op, "error", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func NewRouter(svc *orchestrator.Service, internalToken string, readyCheck func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	r.Get("/healthz", telemetry.HealthzHandler)
	r.Get("/readyz", telemetry.ReadyzHandler(readyCheck))
	r.Handle("/metrics", telemetry.MetricsHandler())

	r.Group(func(ar chi.Router) {
		ar.Use(auth.RequireInternalToken(internalToken))

		ar.Get("/runners", func(w http.ResponseWriter, r *http.Request) {
			list, err := svc.ListRunners(r.Context())
			if err != nil {
				internalErr(w, "list_runners", err)
				return
			}
			writeJSON(w, http.StatusOK, list)
		})

		ar.Get("/runners/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			rec, err := svc.GetRunner(r.Context(), siteID)
			if err != nil {
				if errors.Is(err, orchestrator.ErrNotFound) {
					http.Error(w, "runner not found", http.StatusNotFound)
					return
				}
				internalErr(w, "get_runner", err)
				return
			}
			writeJSON(w, http.StatusOK, rec)
		})

		ar.Get("/runners/{siteId}/token", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			res, err := svc.GetRunnerAuth(r.Context(), siteID)
			if err != nil {
				if errors.Is(err, orchestrator.ErrNotFound) {
					http.Error(w, "runner not found", http.StatusNotFound)
					return
				}
				internalErr(w, "get_runner_auth", err)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		ar.Put("/runners/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			var req internalclient.EnsureRunnerRequest
			if err := decodeJSONBody(w, r, &req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if req.GRPCPort < 0 || req.GRPCPort > 65535 {
				http.Error(w, "grpcPort must be between 0 and 65535", http.StatusBadRequest)
				return
			}
			if req.DesiredState != "STOPPED" && strings.TrimSpace(req.Conf) == "" {
				http.Error(w, "conf is required when desiredState is RUNNING", http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			rec, err := svc.EnsureRunner(opCtx, siteID, req)
			if err != nil {
				if errors.Is(err, orchestrator.ErrTunnelsDisabled) {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				internalErr(w, "ensure_runner", err)
				return
			}
			writeJSON(w, http.StatusOK, rec)
		})

		ar.Delete("/runners/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.DeleteRunner(opCtx, siteID); err != nil {
				internalErr(w, "delete_runner", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Post("/runners/{siteId}/restart", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.RestartRunner(opCtx, siteID); err != nil {
				internalErr(w, "restart_runner", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		// Managed per-site WireGuard VPN Server endpoints (LOCAL + REMOTE autonomous nodes)
		ar.Get("/vpn-servers", func(w http.ResponseWriter, r *http.Request) {
			list, err := svc.ListVPNServers(r.Context())
			if err != nil {
				internalErr(w, "list_vpn_servers", err)
				return
			}
			writeJSON(w, http.StatusOK, list)
		})

		ar.Get("/vpn-servers/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			rec, err := svc.GetVPNServer(r.Context(), siteID)
			if err != nil {
				if errors.Is(err, orchestrator.ErrNotFound) {
					http.Error(w, "vpn server not found", http.StatusNotFound)
					return
				}
				internalErr(w, "get_vpn_server", err)
				return
			}
			writeJSON(w, http.StatusOK, rec)
		})

		ar.Put("/vpn-servers/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			var req internalclient.VPNServerConfPayload
			if err := decodeJSONBody(w, r, &req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if err := validateVPNServerPayload(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			rec, err := svc.EnsureVPNServer(opCtx, siteID, req)
			if err != nil {
				if errors.Is(err, orchestrator.ErrVPNDisabled) {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				internalErr(w, "ensure_vpn_server", err)
				return
			}
			writeJSON(w, http.StatusOK, rec)
		})

		ar.Delete("/vpn-servers/{siteId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.DeleteVPNServer(opCtx, siteID); err != nil {
				internalErr(w, "delete_vpn_server", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Post("/vpn-servers/{siteId}/restart", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.RestartVPNServer(opCtx, siteID); err != nil {
				if errors.Is(err, orchestrator.ErrNotFound) {
					http.Error(w, "vpn server not found", http.StatusNotFound)
					return
				}
				internalErr(w, "restart_vpn_server", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Post("/vpn-servers/{siteId}/peers", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			var req internalclient.VPNUpsertPeerRequest
			if err := decodeJSONBody(w, r, &req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if strings.TrimSpace(req.Peer.PublicKey) == "" || len(req.Peer.AllowedIPs) == 0 {
				http.Error(w, "peer publicKey and allowedIps are required", http.StatusBadRequest)
				return
			}
			if err := validateVPNServerPayload(&req.UpdatedServer); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.UpsertVPNPeer(opCtx, siteID, req); err != nil {
				if errors.Is(err, orchestrator.ErrVPNDisabled) {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				internalErr(w, "upsert_vpn_peer", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ar.Post("/vpn-servers/{siteId}/peers/remove", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			var req internalclient.VPNRemovePeerRequest
			if err := decodeJSONBody(w, r, &req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if strings.TrimSpace(req.PublicKey) == "" {
				http.Error(w, "publicKey is required", http.StatusBadRequest)
				return
			}
			if err := validateVPNServerPayload(&req.UpdatedServer); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			opCtx, cancel := detachedOpContext(r)
			defer cancel()
			if err := svc.RemoveVPNPeer(opCtx, siteID, req); err != nil {
				if errors.Is(err, orchestrator.ErrVPNDisabled) {
					http.Error(w, err.Error(), http.StatusServiceUnavailable)
					return
				}
				internalErr(w, "remove_vpn_peer", err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	})

	return r
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
