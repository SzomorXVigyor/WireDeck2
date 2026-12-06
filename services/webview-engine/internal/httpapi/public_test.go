package httpapi

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/sitecache"
)

func TestWebViewOpenAPI_RoleSeparationAndPreUpgradeWSAuth(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSignerFromKey(key, "k1", 5*time.Minute)
	verifier := auth.NewLocalVerifier("k1", signer.PublicKey())

	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(internalclient.SiteAuthzResponse{
			Allowed:        true,
			Role:           "SITE_MEMBER",
			IsActive:       true,
			WebviewEnabled: true,
			LanSubnets:     []string{"172.21.0.0/24"},
		})
	}))
	defer iamMock.Close()

	cache := sitecache.New(internalclient.NewHTTPClient(iamMock.URL, "tok", 5*time.Second), nil)
	hub := engine.NewTelemetryHub(30*time.Second, nil)
	svc := engine.NewService(nil, nil, cache, hub, nil, false)
	handler := NewPublicRouter(svc, hub, verifier, cache, true)

	// 1. OpenAPI 3.1 spec served and includes history endpoints
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webview/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 openapi.json, got %d", rec.Code)
	}
	var spec map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("openapi.json invalid JSON: %v", err)
	}
	paths, _ := spec["paths"].(map[string]any)
	for _, want := range []string{
		"/api/v1/webview/sites/{siteId}/history",
		"/api/v1/webview/sites/{siteId}/history/keys",
		"/api/v1/webview/alarms",
		"/api/v1/webview/alarms/summary",
		"/api/v1/webview/sites/{siteId}/alarms",
		"/api/v1/webview/sites/{siteId}/alarms/{eventId}/ack",
		"/api/v1/webview/sites/{siteId}/operator/alarm-rules",
	} {
		if _, ok := paths[want]; !ok {
			t.Fatalf("expected OpenAPI spec to contain %s", want)
		}
	}

	// 2. SITE_MEMBER must get 403 Forbidden on Site Operator routes (devices & alarm-rules)
	tok, _, _ := signer.IssueAccessToken(uuid.New(), "member@example.com", false)
	siteID := uuid.New().String()
	for _, opPath := range []string{
		"/api/v1/webview/sites/" + siteID + "/operator/devices",
		"/api/v1/webview/sites/" + siteID + "/operator/alarm-rules",
	} {
		req := httptest.NewRequest(http.MethodGet, opPath, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for SITE_MEMBER on %s, got %d: %s", opPath, rec.Code, rec.Body.String())
		}
	}

	// 3. Unauthenticated / invalid WebSocket ticket must be rejected with HTTP 401 before upgrade
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webview/stream", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing WS ticket, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webview/stream?ticket=bogus", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid WS ticket, got %d", rec.Code)
	}
}

func TestToSanitizedPortalMappingDTO_PreservesDataTypeAndNameWhileStrippingModbusAddressing(t *testing.T) {
	portalID := uuid.New()
	m := models.RegisterMapping{
		ID:       uuid.New(),
		DeviceID: uuid.New(),
		SiteID:   uuid.New(),
		Name:     "Supply Setpoint",
		IsActive: true,
		ProtocolAttributes: map[string]any{
			"slaveAddress":    1,
			"functionCode":    "READ_HOLDING",
			"registerAddress": 40010,
			"wordOrder":       "BIG",
			"dataType":        "INT16",
			"unit":            "C",
			"precision":       1,
			"writeMin":        -20.0,
			"writeMax":        80.0,
			"accessMode":      "READ_WRITE",
		},
	}

	dto := toSanitizedPortalMappingDTO(m, portalID, true)
	if dto.SiteID != portalID {
		t.Fatalf("expected siteId=%s, got %s", portalID, dto.SiteID)
	}
	if dto.DeviceID != uuid.Nil {
		t.Fatalf("expected deviceId stripped, got %s", dto.DeviceID)
	}
	if dto.Name != "Supply Setpoint" {
		t.Fatalf("expected logical register name preserved, got %q", dto.Name)
	}
	if dto.ProtocolAttributes["dataType"] != "INT16" {
		t.Fatalf("expected dataType=INT16 preserved, got %v", dto.ProtocolAttributes["dataType"])
	}
	for _, forbidden := range []string{"slaveAddress", "functionCode", "registerAddress", "wordOrder"} {
		if _, leaked := dto.ProtocolAttributes[forbidden]; leaked {
			t.Fatalf("expected %s stripped from sanitized portal mapping DTO", forbidden)
		}
	}

	readOnlyDTO := toSanitizedPortalMappingDTO(m, portalID, false)
	if readOnlyDTO.ProtocolAttributes["accessMode"] != "READ" {
		t.Fatalf("expected accessMode forced to READ when canWrite=false, got %v", readOnlyDTO.ProtocolAttributes["accessMode"])
	}
}
