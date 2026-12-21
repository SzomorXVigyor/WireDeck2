package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/telemetry"
	"wiredeck/services/core-iam/internal/service"
)

// NewInternalRouter builds the :8081 internal control-plane router (never routed by Traefik).
func NewInternalRouter(svc *service.IAMService, internalToken string, readyCheck func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	// Unauthenticated operational probes (internal network only)
	r.Get("/healthz", telemetry.HealthzHandler)
	r.Get("/readyz", telemetry.ReadyzHandler(readyCheck))
	r.Handle("/metrics", telemetry.MetricsHandler())

	// Authenticated internal service-to-service endpoints
	r.Route("/internal", func(ir chi.Router) {
		ir.Use(auth.RequireInternalToken(internalToken))

		ir.Get("/sites/runtime-state", func(w http.ResponseWriter, r *http.Request) {
			states, err := svc.InternalRuntimeStates(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, states)
		})

		ir.Get("/sites/{siteId}/authz", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			userID, err := uuid.Parse(r.URL.Query().Get("user_id"))
			if err != nil {
				http.Error(w, "invalid user_id", http.StatusBadRequest)
				return
			}
			res, err := svc.InternalAuthz(r.Context(), siteID, userID)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "site not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		ir.Get("/sites/{siteId}/runner-conf", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			res, err := svc.InternalRunnerConf(r.Context(), siteID)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "site not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		ir.Get("/sites/{siteId}/runner-auth", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			res, err := svc.InternalRunnerAuth(r.Context(), siteID)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "runner not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		ir.Post("/sites/{siteId}/drain", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			svc.InternalDrainSite(r.Context(), siteID)
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Get("/users/{userId}/sites", func(w http.ResponseWriter, r *http.Request) {
			userID, err := uuid.Parse(chi.URLParam(r, "userId"))
			if err != nil {
				http.Error(w, "invalid userId", http.StatusBadRequest)
				return
			}
			res, err := svc.InternalUserWebviewSites(r.Context(), userID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		ir.Post("/users/lookup", func(w http.ResponseWriter, r *http.Request) {
			var req internalclient.UserLookupRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			emails, matching, err := svc.InternalLookupUsers(r.Context(), req.UserIDs, req.Query)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, internalclient.UserLookupResponse{
				Emails:          emails,
				MatchingUserIDs: matching,
			})
		})

		// Universal orchestrator node synchronization and telemetry
		handleHeartbeat := func(w http.ResponseWriter, r *http.Request) {
			var req internalclient.VPNNodeHeartbeatRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			node, err := svc.HandleVPNNodeHeartbeat(r.Context(), req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, node)
		}
		ir.Post("/nodes/heartbeat", handleHeartbeat)

		ir.Get("/nodes/{nodeName}/runners/desired", func(w http.ResponseWriter, r *http.Request) {
			nodeName := chi.URLParam(r, "nodeName")
			specs, err := svc.InternalDesiredRunnersForNode(r.Context(), nodeName)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "node not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, specs)
		})

		ir.Get("/vpn-nodes/{nodeName}/desired", func(w http.ResponseWriter, r *http.Request) {
			nodeName := chi.URLParam(r, "nodeName")
			list, err := svc.InternalVPNNodeDesired(r.Context(), nodeName)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "node not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, list)
		})

		ir.Get("/vpn-nodes/{nodeName}/sites/{siteId}/vpn-conf", func(w http.ResponseWriter, r *http.Request) {
			nodeName := chi.URLParam(r, "nodeName")
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			res, err := svc.InternalVPNNodeSiteConf(r.Context(), nodeName, siteID)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					http.Error(w, "vpn server not found", http.StatusNotFound)
					return
				}
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})

		handleTelemetry := func(w http.ResponseWriter, r *http.Request) {
			nodeName := chi.URLParam(r, "nodeName")
			var batch internalclient.VPNNodeTelemetryBatch
			if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
				http.Error(w, "invalid JSON payload", http.StatusBadRequest)
				return
			}
			if err := svc.InternalVPNNodeTelemetry(r.Context(), nodeName, batch); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
		ir.Post("/nodes/{nodeName}/telemetry", handleTelemetry)
	})

	return r
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
