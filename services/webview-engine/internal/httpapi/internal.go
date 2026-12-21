package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/telemetry"
	"wiredeck/services/webview-engine/internal/engine"
)

// NewInternalRouter builds the :8081 control-plane API (never routed by Traefik).
func NewInternalRouter(svc *engine.Service, internalToken string, dbPing func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	r.Get("/healthz", telemetry.HealthzHandler)
	r.Get("/readyz", telemetry.ReadyzHandler(dbPing))
	r.Handle("/metrics", telemetry.MetricsHandler())

	r.Route("/internal", func(ir chi.Router) {
		ir.Use(auth.RequireInternalToken(internalToken))

		ir.Post("/sites/{siteId}/drain", func(w http.ResponseWriter, req *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(req, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			svc.DrainSite(siteID)
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/sites/{siteId}/data", func(w http.ResponseWriter, req *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(req, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			if err := svc.DeleteSiteData(req.Context(), siteID); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/sites/{siteId}/members/{userId}", func(w http.ResponseWriter, req *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(req, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			userID, err := uuid.Parse(chi.URLParam(req, "userId"))
			if err != nil {
				http.Error(w, "invalid userId", http.StatusBadRequest)
				return
			}
			svc.HandleMemberRemoved(siteID, userID)
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/users/{userId}", func(w http.ResponseWriter, req *http.Request) {
			userID, err := uuid.Parse(chi.URLParam(req, "userId"))
			if err != nil {
				http.Error(w, "invalid userId", http.StatusBadRequest)
				return
			}
			svc.HandleUserRevoked(userID)
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Post("/users/scrub-email", func(w http.ResponseWriter, req *http.Request) {
			var body internalclient.ScrubUserEmailRequest
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				http.Error(w, "invalid body", http.StatusBadRequest)
				return
			}
			if _, err := svc.ScrubNotificationEmail(req.Context(), body.Email); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Get("/history/usage", func(w http.ResponseWriter, req *http.Request) {
			report, err := svc.GetTSDBUsage(req.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(report)
		})

		ir.Delete("/portals/{portalId}", func(w http.ResponseWriter, req *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(req, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			if err := svc.DeletePortalData(req.Context(), portalID); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Post("/portals/{portalId}/disconnect", func(w http.ResponseWriter, req *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(req, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			svc.DisconnectPortalSessions(portalID)
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Post("/portals/{portalId}/endpoints-changed", func(w http.ResponseWriter, req *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(req, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			var body internalclient.PortalEndpointsChangedRequest
			// A missing or malformed body must not read as "no endpoints": that would unlink every portal resource.
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				http.Error(w, "invalid body", http.StatusBadRequest)
				return
			}
			svc.HandlePortalEndpointsChanged(req.Context(), portalID, body.AllowedEndpoints)
			w.WriteHeader(http.StatusNoContent)
		})
	})

	return r
}
