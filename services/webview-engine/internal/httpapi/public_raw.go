package httpapi

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/sitecache"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/history"
)

// registerRawRoutes adds the two routes outside the OpenAPI schema: the telemetry WebSocket and the CSV download.
// Both check access themselves.
func registerRawRoutes(r chi.Router, svc *engine.Service, hub *engine.TelemetryHub, verifier *auth.Verifier, cache *sitecache.Cache) {
	// Multiplexed telemetry WebSocket authenticated via single-use 30s ticket BEFORE upgrade.
	r.Get("/api/v1/webview/stream", func(w http.ResponseWriter, req *http.Request) {
		rawTicket := req.URL.Query().Get("ticket")
		if rawTicket == "" {
			http.Error(w, "missing ticket", http.StatusUnauthorized)
			return
		}
		ticket, err := svc.PrepareWS(req.Context(), rawTicket)
		if err != nil {
			if errors.Is(err, engine.ErrInvalidTicket) {
				http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
			} else {
				http.Error(w, "site WebView access denied", http.StatusForbidden)
			}
			return
		}
		ws, err := websocket.Accept(w, req, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}
		hub.ServeConn(req.Context(), ws, ticket)
	})

	// Authenticated CSV history export endpoint (raw HTTP response for file download)
	r.Get("/api/v1/webview/sites/{siteId}/history/export.csv", func(w http.ResponseWriter, req *http.Request) {
		rawAuth := req.Header.Get("Authorization")
		if len(rawAuth) < 8 || rawAuth[:7] != "Bearer " {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		claims, err := verifier.Verify(req.Context(), rawAuth[7:])
		if err != nil {
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}
		siteID, err := uuid.Parse(chi.URLParam(req, "siteId"))
		if err != nil {
			http.Error(w, "invalid siteId", http.StatusBadRequest)
			return
		}
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			http.Error(w, "invalid token subject", http.StatusUnauthorized)
			return
		}
		authz, err := cache.CheckAuthz(req.Context(), siteID, userID)
		if err != nil || !authz.Allowed || !authz.WebviewEnabled {
			http.Error(w, "WebView access denied for this site", http.StatusForbidden)
			return
		}

		mappingIDs, from, to, err := parseHistoryQueryParams(req.URL.Query().Get("mappingIds"), req.URL.Query().Get("from"), req.URL.Query().Get("to"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var res *engine.HistoryQueryResponse
		if authz.ScopeType == "PORTAL" {
			res, err = svc.QueryPortalHistory(req.Context(), authz, mappingIDs, from, to)
		} else {
			res, err = svc.QueryHistory(req.Context(), siteID, mappingIDs, from, to)
		}
		if err != nil {
			if errors.Is(err, history.ErrHistoryUnavailable) {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			if api.IsValidationError(err) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			slog.Error("history_csv_export_failed", "site_id", siteID, "error", err)
			http.Error(w, "failed to export history", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="history-%s.csv"`, siteID.String()[:8]))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"timestamp", "device", "register", "unit", "value", "min", "max", "samples"})
		for _, ser := range res.Series {
			factor := math.Pow10(-ser.Precision)
			decimals := ser.Precision
			if decimals < 0 {
				decimals = 0
			}
			fmtScaled := func(v *float64) string {
				if v == nil {
					return ""
				}
				return strconv.FormatFloat(*v*factor, 'f', decimals, 64)
			}
			for _, pt := range ser.Points {
				_ = cw.Write([]string{
					pt.Time.UTC().Format(time.RFC3339),
					ser.DeviceName,
					ser.RegisterName,
					ser.Unit,
					fmtScaled(pt.Value),
					fmtScaled(pt.Min),
					fmtScaled(pt.Max),
					strconv.FormatInt(pt.Count, 10),
				})
			}
		}
		cw.Flush()
	})
}
