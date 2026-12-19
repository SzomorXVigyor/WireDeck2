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
	"wiredeck/services/webvnc-proxy/internal/proxy"
)

func NewInternalRouter(svc *proxy.Service, internalToken string, readyCheck func(context.Context) error) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	r.Get("/healthz", telemetry.HealthzHandler)
	r.Get("/readyz", telemetry.ReadyzHandler(readyCheck))
	r.Handle("/metrics", telemetry.MetricsHandler())

	r.Route("/internal", func(ir chi.Router) {
		ir.Use(auth.RequireInternalToken(internalToken))

		ir.Post("/sites/{siteId}/drain", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			svc.DrainSite(r.Context(), siteID, "runner_drain")
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/sites/{siteId}/data", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			if err := svc.DeleteSiteData(r.Context(), siteID); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/sites/{siteId}/members/{userId}", func(w http.ResponseWriter, r *http.Request) {
			siteID, err := uuid.Parse(chi.URLParam(r, "siteId"))
			if err != nil {
				http.Error(w, "invalid siteId", http.StatusBadRequest)
				return
			}
			userID, err := uuid.Parse(chi.URLParam(r, "userId"))
			if err != nil {
				http.Error(w, "invalid userId", http.StatusBadRequest)
				return
			}
			svc.DrainUserSite(r.Context(), siteID, userID, "access_revoked")
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/users/{userId}", func(w http.ResponseWriter, r *http.Request) {
			userID, err := uuid.Parse(chi.URLParam(r, "userId"))
			if err != nil {
				http.Error(w, "invalid userId", http.StatusBadRequest)
				return
			}
			svc.DrainUser(r.Context(), userID, "access_revoked")
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Delete("/portals/{portalId}", func(w http.ResponseWriter, r *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(r, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			if err := svc.DeletePortalData(r.Context(), portalID); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Post("/portals/{portalId}/disconnect", func(w http.ResponseWriter, r *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(r, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			svc.DrainPortal(r.Context(), portalID, "portal_deactivated")
			w.WriteHeader(http.StatusNoContent)
		})

		ir.Post("/portals/{portalId}/endpoints-changed", func(w http.ResponseWriter, r *http.Request) {
			portalID, err := uuid.Parse(chi.URLParam(r, "portalId"))
			if err != nil {
				http.Error(w, "invalid portalId", http.StatusBadRequest)
				return
			}
			var req internalclient.PortalEndpointsChangedRequest
			// A missing or malformed body must not read as "no endpoints": that would unlink every portal resource.
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid body", http.StatusBadRequest)
				return
			}
			svc.HandlePortalEndpointsChanged(r.Context(), portalID, req.AllowedEndpoints)
			w.WriteHeader(http.StatusNoContent)
		})
	})

	return r
}
