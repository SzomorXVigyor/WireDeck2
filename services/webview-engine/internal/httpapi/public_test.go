package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/models"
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
		"/api/v1/webview/sites/{siteId}/operator/mappings/import-formats",
		"/api/v1/webview/sites/{siteId}/operator/mappings/import",
		"/api/v1/webview/sites/{siteId}/operator/vconf/export",
		"/api/v1/webview/sites/{siteId}/operator/vconf/preview",
		"/api/v1/webview/sites/{siteId}/operator/vconf/import",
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
		"/api/v1/webview/sites/" + siteID + "/operator/mappings/import-formats",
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

	dto := toSanitizedPortalMappingDTO(m, portalID)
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
}

func TestSubSitePortalRejectsDirectResourceCreation(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSignerFromKey(key, "k1", 5*time.Minute)
	verifier := auth.NewLocalVerifier("k1", signer.PublicKey())

	physSiteID := uuid.New()
	portalID := uuid.New()
	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(internalclient.SiteAuthzResponse{
			Allowed:          true,
			SiteID:           physSiteID,
			PortalID:         &portalID,
			ScopeType:        "PORTAL",
			Role:             "SITE_OPERATOR",
			IsActive:         true,
			WebviewEnabled:   true,
			LanSubnets:       []string{"172.21.0.0/24"},
			AllowedEndpoints: []string{"172.21.0.10/32"},
		})
	}))
	defer iamMock.Close()

	cache := sitecache.New(internalclient.NewHTTPClient(iamMock.URL, "tok", 5*time.Second), nil)
	hub := engine.NewTelemetryHub(30*time.Second, nil)
	svc := engine.NewService(nil, nil, cache, hub, nil, false)
	handler := NewPublicRouter(svc, hub, verifier, cache, false)

	tok, _, err := signer.IssueAccessToken(uuid.New(), "op@example.com", false)
	if err != nil {
		t.Fatal(err)
	}

	dummyID := uuid.New().String()
	base := "/api/v1/webview/sites/" + portalID.String() + "/operator"
	cases := []struct {
		name string
		path string
		body string
	}{
		{
			name: "create device",
			path: base + "/devices",
			body: `{"name":"PLC","host":"172.21.0.10","port":502,"protocol":"MODBUS_TCP"}`,
		},
		{
			name: "create mapping",
			path: base + "/mappings",
			body: `{"deviceId":"` + dummyID + `","name":"Temp","protocolAttributes":{"slaveAddress":1,"functionCode":"READ_HOLDING","registerAddress":0,"dataType":"INT16","wordOrder":"BIG","accessMode":"READ"}}`,
		},
		{
			name: "import mapping file",
			path: base + "/mappings/import",
			body: `{"deviceId":"` + dummyID + `","format":"controlcore_txt","content":"Modbus Addresses for Device: comm.IO(1)\n00001, AV1, C, X10,"}`,
		},
		{
			name: "create dashboard",
			path: base + "/dashboards",
			body: `{"name":"Overview"}`,
		},
		{
			name: "create widget",
			path: base + "/dashboards/" + dummyID + "/widgets",
			body: `{"name":"Tile","widgetType":"display"}`,
		},
		{
			name: "create history entry",
			path: base + "/history-entries",
			body: `{"registerMappingId":"` + dummyID + `","pollIntervalSeconds":60,"retentionDays":30}`,
		},
		{
			name: "create alarm rule",
			path: base + "/alarm-rules",
			body: `{"registerMappingId":"` + dummyID + `","name":"High Temp","condition":"GT","threshold":80,"severity":"WARNING"}`,
		},
		{
			name: "vconf export",
			path: base + "/vconf/export",
			body: `{"deviceIds":["` + dummyID + `"]}`,
		},
		{
			name: "vconf preview",
			path: base + "/vconf/preview",
			body: `{"content":"{}"}`,
		},
		{
			name: "vconf import",
			path: base + "/vconf/import",
			body: `{"content":"{}"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 on sub-site %s, got %d: %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSubSiteCannotModifyLinkedResources(t *testing.T) {
	portalID := uuid.New()
	do := newOperatorClient(t, internalclient.SiteAuthzResponse{
		ScopeType: "PORTAL", SiteID: uuid.New(), PortalID: &portalID, AllowedEndpoints: []string{"172.21.0.10/32"},
	})

	id := uuid.NewString()
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPatch, "/devices/" + id, `{"name":"x"}`},
		{http.MethodPatch, "/mappings/" + id, `{"name":"x"}`},
		{http.MethodPatch, "/history-entries/" + id, `{"isActive":false}`},
		{http.MethodPatch, "/alarm-rules/" + id, `{"name":"x"}`},
		{http.MethodPatch, "/dashboards/" + id, `{"name":"x"}`},
		{http.MethodPatch, "/dashboards/" + id, `{"isDefault":true,"pollIntervalMs":2000}`},
		{http.MethodPatch, "/dashboards/" + id, `{"layout":{"density":"compact"}}`},
		{http.MethodPatch, "/widgets/" + id, `{"name":"x"}`},
		{http.MethodDelete, "/widgets/" + id, ""},
		{http.MethodPost, "/dashboards/" + id + "/widgets/reorder", `{"widgetIds":["` + id + `"]}`},
	} {
		// The service has no database, so anything but an early 403 would panic.
		if rec := do(tc.method, portalID.String()+"/operator"+tc.path, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s %s: expected 403, got %d: %s", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
}

func TestUploadsAcceptAdvertisedSizes(t *testing.T) {
	do := newOperatorClient(t, internalclient.SiteAuthzResponse{LanSubnets: []string{"172.21.0.0/24"}})
	siteID := uuid.NewString()

	// Not a valid document: 422 means the body got past the size limit and reached the parser.
	content := strings.Repeat("x", 5<<20)
	for _, path := range []string{"/operator/vconf/preview", "/operator/vconf/import"} {
		if rec := do(http.MethodPost, siteID+path, `{"content":"`+content+`"}`); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("5 MiB to %s: expected 422, got %d", path, rec.Code)
		}
	}

	// A site may hold up to 100000 registers, and an import can select all of them.
	names := strings.TrimSuffix(strings.Repeat(`"r",`, 100000), ",")
	rec := do(http.MethodPost, siteID+"/operator/vconf/import", `{"content":"{}","registerNames":[`+names+`]}`)
	if rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), "registerNames") {
		t.Errorf("100000 register names: expected only the document to be rejected, got %d: %.200s", rec.Code, rec.Body.String())
	}
}

// newOperatorClient returns a function that calls /api/v1/webview/sites/<path> as a Site Operator on a router without a database.
func newOperatorClient(t *testing.T, authz internalclient.SiteAuthzResponse) func(method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSignerFromKey(key, "k1", 5*time.Minute)
	authz.Allowed, authz.Role, authz.IsActive, authz.WebviewEnabled = true, "SITE_OPERATOR", true, true
	iamMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(authz)
	}))
	t.Cleanup(iamMock.Close)

	cache := sitecache.New(internalclient.NewHTTPClient(iamMock.URL, "tok", 5*time.Second), nil)
	hub := engine.NewTelemetryHub(30*time.Second, nil)
	handler := NewPublicRouter(engine.NewService(nil, nil, cache, hub, nil, false), hub, auth.NewLocalVerifier("k1", signer.PublicKey()), cache, false)
	tok, _, err := signer.IssueAccessToken(uuid.New(), "op@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	return func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/webview/sites/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
}
