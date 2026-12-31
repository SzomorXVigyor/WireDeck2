package httpapi

import (
	"bytes"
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
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/service"
)

func TestOpenAPISchemaAndAdminSeparation(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSignerFromKey(key, "test-k1", 5*time.Minute)
	verifier := auth.NewLocalVerifier("test-k1", signer.PublicKey())
	svc := service.NewIAMService(nil, service.Config{}, signer, nil, nil, nil, nil)

	handler := NewPublicRouter(svc, verifier, PublicRouterOptions{EnableDocs: true, CookieSecure: false})

	// 1. OpenAPI 3.1 JSON is served and includes Auth, User, Site Admin, and Platform Admin routes
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from openapi.json, got %d: %s", rec.Code, rec.Body.String())
	}
	var spec map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("openapi.json invalid JSON: %v", err)
	}
	paths, _ := spec["paths"].(map[string]any)
	for _, wantPath := range []string{
		"/api/v1/iam/public-config",
		"/api/v1/iam/legal",
		"/api/v1/iam/legal/{doc}",
		"/api/v1/iam/auth/login",
		"/api/v1/iam/auth/verify-token",
		"/api/v1/iam/auth/accept-invite",
		"/api/v1/iam/auth/reset-password",
		"/api/v1/iam/me/change-password",
		"/api/v1/iam/me/logout-all",
		"/api/v1/iam/me/delete",
		"/api/v1/iam/sites/{siteId}/operator/settings",
		"/api/v1/iam/sites/{siteId}/operator/members/invite",
		"/api/v1/iam/sites/{siteId}/operator/members/{userId}",
		"/api/v1/iam/sites/{siteId}/operator/members/{userId}/resend-invite",
		"/api/v1/iam/sites/{siteId}/operator/vpn/peers",
		"/api/v1/iam/sites/{siteId}/operator/vpn/peers/{peerId}",
		"/api/v1/iam/sites/{siteId}/operator/vpn/peers/{peerId}/config",
		"/api/v1/iam/sites/{siteId}/operator/portals",
		"/api/v1/iam/sites/{siteId}/operator/portals/{portalId}",
		"/api/v1/iam/sites/{siteId}/operator/portals/{portalId}/endpoints",
		"/api/v1/iam/admin/sites/{siteId}/conf",
		"/api/v1/iam/admin/sites/{siteId}/members",
		"/api/v1/iam/admin/sites/{siteId}/members/{userId}",
		"/api/v1/iam/admin/users",
		"/api/v1/iam/admin/users/{userId}/resend-invite",
		"/api/v1/iam/admin/sites",
		"/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router",
		"/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/check-updates",
		"/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/update-channel",
		"/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/install-update",
	} {
		if _, ok := paths[wantPath]; !ok {
			t.Fatalf("expected OpenAPI spec to contain path %s", wantPath)
		}
	}
	// WireGuard conf rotation must NEVER be exposed under site-operator routes
	if _, leaked := paths["/api/v1/iam/sites/{siteId}/admin/conf"]; leaked {
		t.Fatal("WireGuard conf route must exist strictly under /api/v1/iam/admin/sites/{siteId}/conf")
	}
	// Site Operator VPN peer PATCH schema must expose isEnabled alongside name & notes
	rawSpec := rec.Body.String()
	if opPeerPath, ok := paths["/api/v1/iam/sites/{siteId}/operator/vpn/peers/{peerId}"].(map[string]any); !ok || opPeerPath["patch"] == nil {
		t.Fatalf("expected PATCH operation on operator VPN peer path, got %v", opPeerPath)
	}
	if !bytes.Contains([]byte(rawSpec), []byte(`"siteOperatorUpdateVPNPeer"`)) {
		t.Fatal("expected siteOperatorUpdateVPNPeer operationId in OpenAPI spec")
	}
	if schemas, ok := spec["components"].(map[string]any)["schemas"].(map[string]any); ok {
		opPeerPatchReq, _ := schemas["OperatorUpdateVPNPeerReqBody"].(map[string]any)
		props, _ := opPeerPatchReq["properties"].(map[string]any)
		if _, hasIsEnabled := props["isEnabled"]; !hasIsEnabled {
			t.Fatalf("expected OperatorUpdateVPNPeerReqBody to expose isEnabled, got properties: %v", props)
		}
	}

	// 2. Strict schema validation rejects invalid email & unknown fields with 422
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/login",
		bytes.NewBufferString(`{"email":"not-an-email","password":"123","unexpectedField":true}`))
	badReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, badReq)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on schema violation, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Non-admin JWT is blocked with 403 on Platform Admin router group
	userTok, _, err := signer.IssueAccessToken(uuid.New(), "operator@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	adminReq := httptest.NewRequest(http.MethodGet, "/api/v1/iam/admin/users", nil)
	adminReq.Header.Set("Authorization", "Bearer "+userTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, adminReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin calling /admin/users, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Unauthenticated request to /api/v1/iam/me is rejected with 401
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /me, got %d", rec.Code)
	}

	// 5. Public JWKS endpoint returns valid RSA key
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/.well-known/jwks.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from jwks.json, got %d", rec.Code)
	}

	// 6. Verify-token returns valid=false cleanly for empty/short tokens and 422 for bad token type
	verifyReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/verify-token",
		bytes.NewBufferString(`{"token":"short","type":"INVITE"}`))
	verifyReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, verifyReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from verify-token, got %d: %s", rec.Code, rec.Body.String())
	}
	var verifyBody struct {
		Valid  bool   `json:"valid"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &verifyBody); err != nil {
		t.Fatalf("verify-token invalid JSON: %v", err)
	}
	if verifyBody.Valid || verifyBody.Reason != "INVALID" {
		t.Fatalf("expected valid=false reason=INVALID, got %+v", verifyBody)
	}

	badVerifyReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/verify-token",
		bytes.NewBufferString(`{"token":"abc","type":"UNKNOWN"}`))
	badVerifyReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, badVerifyReq)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid verify-token type, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Platform Admin cannot self-delete via /me/delete or /admin/users/{ownId}
	adminID := uuid.New()
	adminTok, _, err := signer.IssueAccessToken(adminID, "admin@example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	selfDelReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/me/delete",
		bytes.NewBufferString(`{"currentPassword":"some-password"}`))
	selfDelReq.Header.Set("Content-Type", "application/json")
	selfDelReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, selfDelReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for platform admin calling /me/delete, got %d: %s", rec.Code, rec.Body.String())
	}

	adminSelfDelReq := httptest.NewRequest(http.MethodDelete, "/api/v1/iam/admin/users/"+adminID.String(), nil)
	adminSelfDelReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, adminSelfDelReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for platform admin deleting own user via /admin/users/{id}, got %d: %s", rec.Code, rec.Body.String())
	}

	// 8. Public legal links & public config endpoints return configured values and sanitize invalid support emails
	legalSvc := service.NewIAMService(nil, service.Config{
		PrivacyPolicyURL:  "https://storage.example.com/privacy.txt",
		TermsOfServiceURL: "https://storage.example.com/terms.txt",
		SupportEmail:      "  support@example.com  ",
	}, signer, nil, nil, nil, nil)
	legalHandler := NewPublicRouter(legalSvc, verifier, PublicRouterOptions{EnableDocs: false, CookieSecure: false})

	rec = httptest.NewRecorder()
	legalHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/public-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /public-config, got %d: %s", rec.Code, rec.Body.String())
	}
	var pubCfg service.PublicConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &pubCfg); err != nil {
		t.Fatalf("invalid JSON from /public-config: %v", err)
	}
	if pubCfg.SupportEmail != "support@example.com" || pubCfg.Environment != "production" {
		t.Fatalf("unexpected public config: %+v", pubCfg)
	}

	stagingSvc := service.NewIAMService(nil, service.Config{
		AppEnv: "  Staging  ",
	}, signer, nil, nil, nil, nil)
	stagingHandler := NewPublicRouter(stagingSvc, verifier, PublicRouterOptions{EnableDocs: false, CookieSecure: false})
	rec = httptest.NewRecorder()
	stagingHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/public-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /public-config for staging, got %d", rec.Code)
	}
	pubCfg = service.PublicConfig{}
	if err := json.Unmarshal(rec.Body.Bytes(), &pubCfg); err != nil {
		t.Fatalf("invalid JSON from /public-config: %v", err)
	}
	if pubCfg.Environment != "staging" {
		t.Fatalf("expected staging environment, got %q", pubCfg.Environment)
	}

	badSupportSvc := service.NewIAMService(nil, service.Config{
		SupportEmail: "Display <bad@example.com>\r\nBcc: evil@example.com",
		AppEnv:       "bad env/value!",
	}, signer, nil, nil, nil, nil)
	badSupportHandler := NewPublicRouter(badSupportSvc, verifier, PublicRouterOptions{EnableDocs: false, CookieSecure: false})
	rec = httptest.NewRecorder()
	badSupportHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/public-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /public-config with invalid email, got %d", rec.Code)
	}
	pubCfg = service.PublicConfig{}
	if err := json.Unmarshal(rec.Body.Bytes(), &pubCfg); err != nil {
		t.Fatalf("invalid JSON from /public-config: %v", err)
	}
	if pubCfg.SupportEmail != "" || pubCfg.Environment != "production" {
		t.Fatalf("expected invalid support email empty and invalid app env fallback to production, got %+v", pubCfg)
	}

	rec = httptest.NewRecorder()
	legalHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/legal", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /legal, got %d: %s", rec.Code, rec.Body.String())
	}
	var legalBody service.LegalConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &legalBody); err != nil {
		t.Fatalf("invalid JSON from /legal: %v", err)
	}
	if legalBody.PrivacyPolicyURL != "https://storage.example.com/privacy.txt" || legalBody.TermsOfServiceURL != "https://storage.example.com/terms.txt" {
		t.Fatalf("unexpected legal config: %+v", legalBody)
	}

	unacceptedReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/accept-invite",
		bytes.NewBufferString(`{"token":"1234567890123456","password":"ValidPassword123","acceptedLegal":false}`))
	unacceptedReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	legalHandler.ServeHTTP(rec, unacceptedReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when legal docs configured and acceptedLegal=false, got %d: %s", rec.Code, rec.Body.String())
	}

	// 9. Inline legal doc fetch: 404 when disabled, 200 with remote text when LegalDocsInlineView=true
	rec = httptest.NewRecorder()
	legalHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/legal/privacy", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 from /legal/privacy when inlineView is disabled, got %d", rec.Code)
	}

	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("Privacy Policy Line 1\r\nLine 2"))
	}))
	defer remoteSrv.Close()

	inlineSvc := service.NewIAMService(nil, service.Config{
		PrivacyPolicyURL:    remoteSrv.URL + "/privacy.txt",
		LegalDocsInlineView: true,
	}, signer, nil, nil, nil, nil)
	inlineHandler := NewPublicRouter(inlineSvc, verifier, PublicRouterOptions{EnableDocs: false, CookieSecure: false})

	rec = httptest.NewRecorder()
	inlineHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/iam/legal/privacy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /legal/privacy when inlineView enabled, got %d: %s", rec.Code, rec.Body.String())
	}
	var docBody service.LegalDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &docBody); err != nil {
		t.Fatalf("invalid JSON from /legal/privacy: %v", err)
	}
	if docBody.Content != "Privacy Policy Line 1\nLine 2" || docBody.SourceURL != remoteSrv.URL+"/privacy.txt" {
		t.Fatalf("unexpected inline legal doc payload: %+v", docBody)
	}

	// 10. Registration POST (accept-invite) must reject email field in request body (strict schema)
	emailInAcceptReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/accept-invite",
		bytes.NewBufferString(`{"token":"1234567890123456","password":"ValidPassword123","email":"attacker@example.com"}`))
	emailInAcceptReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, emailInAcceptReq)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when email field is supplied to accept-invite, got %d: %s", rec.Code, rec.Body.String())
	}

	// 11. Site Operator invite schema enforces least privilege: role and isPlatformAdmin are rejected with 422
	siteID := uuid.New()
	opInviteWithRole := httptest.NewRequest(http.MethodPost, "/api/v1/iam/sites/"+siteID.String()+"/operator/members/invite",
		bytes.NewBufferString(`{"email":"member@example.com","role":"SITE_OPERATOR"}`))
	opInviteWithRole.Header.Set("Content-Type", "application/json")
	opInviteWithRole.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, opInviteWithRole)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when role is supplied to site operator invite, got %d: %s", rec.Code, rec.Body.String())
	}

	opInviteWithAdmin := httptest.NewRequest(http.MethodPost, "/api/v1/iam/sites/"+siteID.String()+"/operator/members/invite",
		bytes.NewBufferString(`{"email":"member@example.com","isPlatformAdmin":true}`))
	opInviteWithAdmin.Header.Set("Content-Type", "application/json")
	opInviteWithAdmin.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, opInviteWithAdmin)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when isPlatformAdmin is supplied to site operator invite, got %d: %s", rec.Code, rec.Body.String())
	}

	// 12. Platform Admin invite schema & invariants: rejects invalid role enum, admin+memberships, and duplicate siteIds
	adminInviteBadRole := httptest.NewRequest(http.MethodPost, "/api/v1/iam/admin/users",
		bytes.NewBufferString(`{"email":"u@example.com","memberships":[{"siteId":"`+siteID.String()+`","role":"SUPERADMIN"}]}`))
	adminInviteBadRole.Header.Set("Content-Type", "application/json")
	adminInviteBadRole.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, adminInviteBadRole)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid membership role in admin invite, got %d: %s", rec.Code, rec.Body.String())
	}

	adminInviteAdminWithSites := httptest.NewRequest(http.MethodPost, "/api/v1/iam/admin/users",
		bytes.NewBufferString(`{"email":"a@example.com","isPlatformAdmin":true,"memberships":[{"siteId":"`+siteID.String()+`","role":"SITE_OPERATOR"}]}`))
	adminInviteAdminWithSites.Header.Set("Content-Type", "application/json")
	adminInviteAdminWithSites.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, adminInviteAdminWithSites)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when platform admin invite also includes site memberships, got %d: %s", rec.Code, rec.Body.String())
	}

	adminInviteDupSites := httptest.NewRequest(http.MethodPost, "/api/v1/iam/admin/users",
		bytes.NewBufferString(`{"email":"u@example.com","memberships":[{"siteId":"`+siteID.String()+`","role":"SITE_MEMBER"},{"siteId":"`+siteID.String()+`","role":"SITE_OPERATOR"}]}`))
	adminInviteDupSites.Header.Set("Content-Type", "application/json")
	adminInviteDupSites.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, adminInviteDupSites)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for duplicate siteId in admin invite memberships, got %d: %s", rec.Code, rec.Body.String())
	}

	// 13. Site Operator settings, VPN peer edit, and portal schemas strictly reject disallowed fields with 422
	peerID := uuid.New()
	portalID := uuid.New()
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{
			name:   "operator settings rejects vncEnabled",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/settings",
			body:   `{"name":"New Name","vncEnabled":true}`,
		},
		{
			name:   "operator settings rejects webviewEnabled",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/settings",
			body:   `{"name":"New Name","webviewEnabled":true}`,
		},
		{
			name:   "operator settings rejects limits",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/settings",
			body:   `{"name":"New Name","limits":{"maxSubSites":99}}`,
		},
		{
			name:   "operator settings rejects isActive",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/settings",
			body:   `{"name":"New Name","isActive":false}`,
		},
		{
			name:   "operator vpn peer patch rejects non-boolean isEnabled",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/vpn/peers/" + peerID.String(),
			body:   `{"isEnabled":"false"}`,
		},
		{
			name:   "operator vpn peer patch rejects configFormat",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/vpn/peers/" + peerID.String(),
			body:   `{"name":"Boiler Router","configFormat":"WIREGUARD"}`,
		},
		{
			name:   "operator vpn peer patch rejects deviceTemplateKey",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/vpn/peers/" + peerID.String(),
			body:   `{"name":"Boiler Router","deviceTemplateKey":"hex"}`,
		},
		{
			name:   "operator vpn peer patch rejects adminPassword",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/vpn/peers/" + peerID.String(),
			body:   `{"name":"Boiler Router","adminPassword":"secret"}`,
		},
		{
			name:   "operator vpn peer patch rejects assignedIp",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/vpn/peers/" + peerID.String(),
			body:   `{"name":"Boiler Router","assignedIp":"172.22.2.50"}`,
		},
		{
			name:   "operator portal create rejects maxStreams",
			method: http.MethodPost,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/portals",
			body:   `{"name":"Tenant A","maxStreams":64}`,
		},
		{
			name:   "operator portal update rejects maxBps",
			method: http.MethodPatch,
			path:   "/api/v1/iam/sites/" + siteID.String() + "/operator/portals/" + portalID.String(),
			body:   `{"name":"Tenant A","maxBps":1000000}`,
		},
	} {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: expected 422, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}

func TestAccessibleSiteDTOsParentID(t *testing.T) {
	parent, sub := uuid.New(), uuid.New()
	subSite := service.AccessibleSite{
		Site: models.Site{ID: sub}, Role: models.RoleSiteMember, ScopeType: "PORTAL",
		ParentSiteID: &parent, ParentSiteName: "Parent", LanSubnets: []string{"10.0.0.0/24"},
	}
	parentSite := service.AccessibleSite{Site: models.Site{ID: parent}, Role: models.RoleSiteMember, ScopeType: "SITE"}

	only := toAccessibleSiteDTOs([]service.AccessibleSite{subSite}, false)
	if only[0].ParentSiteID != nil {
		t.Fatal("a member of the sub-site alone must not learn its parent")
	}
	both := toAccessibleSiteDTOs([]service.AccessibleSite{subSite, parentSite}, false)
	if both[0].ParentSiteID == nil || *both[0].ParentSiteID != parent {
		t.Fatal("expected the parent ID when the caller can open the parent too")
	}
	if both[0].ParentSiteName != "" || len(both[0].LanSubnets) != 0 {
		t.Fatal("only the parent ID may be added for a member")
	}
}

func TestSiteDTOSilentMaxRegistersOnlyForPlatformAdmin(t *testing.T) {
	maxRegs := 250
	maxHist := 30
	site := models.Site{
		ID: uuid.New(),
		Limits: internalclient.SiteLimits{
			MaxRegisters:        &maxRegs,
			MaxHistoryPerDevice: &maxHist,
		},
	}

	adminDTO := toSiteDTO(site, models.RoleSiteOperator, true)
	if adminDTO.Limits == nil || adminDTO.Limits.MaxRegisters == nil || *adminDTO.Limits.MaxRegisters != 250 {
		t.Fatalf("expected Platform Admin DTO to include maxRegisters=250, got %+v", adminDTO.Limits)
	}
	if adminDTO.Limits.MaxHistoryPerDevice == nil || *adminDTO.Limits.MaxHistoryPerDevice != 30 {
		t.Fatalf("expected Platform Admin DTO to include maxHistoryPerDevice=30, got %+v", adminDTO.Limits)
	}

	opDTO := toSiteDTO(site, models.RoleSiteOperator, false)
	if opDTO.Limits == nil || opDTO.Limits.MaxRegisters != nil {
		t.Fatalf("expected Site Operator DTO to omit silent maxRegisters, got %+v", opDTO.Limits)
	}
	if opDTO.Limits.MaxHistoryPerDevice == nil || *opDTO.Limits.MaxHistoryPerDevice != 30 {
		t.Fatalf("expected Site Operator DTO to include maxHistoryPerDevice=30, got %+v", opDTO.Limits)
	}
}

func TestRefreshClearsStaleCookieOn401AndLogoutAll(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSignerFromKey(key, "test-k1", 5*time.Minute)
	verifier := auth.NewLocalVerifier("test-k1", signer.PublicKey())
	svc := service.NewIAMService(nil, service.Config{}, signer, nil, nil, nil, nil)
	handler := NewPublicRouter(svc, verifier, PublicRouterOptions{CookieSecure: false})

	// 1. Stale refresh cookie rejected with 401 must send Set-Cookie to delete wd2_refresh
	req := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "stale-revoked-token"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid refresh cookie, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != refreshCookieName || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected cleared %s cookie on 401 refresh, got %+v (raw header: %q)", refreshCookieName, cookies, rec.Header().Get("Set-Cookie"))
	}

	// 2. Refresh with no cookie returns 401 without emitting Set-Cookie
	noCookieReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/refresh", nil)
	noCookieRec := httptest.NewRecorder()
	handler.ServeHTTP(noCookieRec, noCookieReq)
	if noCookieRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when refresh cookie missing, got %d", noCookieRec.Code)
	}
	if sc := noCookieRec.Header().Get("Set-Cookie"); sc != "" {
		t.Fatalf("expected no Set-Cookie when no refresh cookie was sent, got %q", sc)
	}

	// 3. POST /api/v1/iam/me/logout-all requires authentication
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodPost, "/api/v1/iam/me/logout-all", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated logout-all, got %d", unauthRec.Code)
	}

	// 4. Authenticated POST /api/v1/iam/me/logout-all returns 204 and clears wd2_refresh
	userTok, _, err := signer.IssueAccessToken(uuid.New(), "user@example.com", false)
	if err != nil {
		t.Fatal(err)
	}
	logoutAllReq := httptest.NewRequest(http.MethodPost, "/api/v1/iam/me/logout-all", nil)
	logoutAllReq.Header.Set("Authorization", "Bearer "+userTok)
	logoutAllRec := httptest.NewRecorder()
	handler.ServeHTTP(logoutAllRec, logoutAllReq)
	if logoutAllRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for logout-all, got %d: %s", logoutAllRec.Code, logoutAllRec.Body.String())
	}
	logoutCookies := logoutAllRec.Result().Cookies()
	if len(logoutCookies) != 1 || logoutCookies[0].Name != refreshCookieName || logoutCookies[0].MaxAge >= 0 {
		t.Fatalf("expected cleared %s cookie on logout-all, got %+v", refreshCookieName, logoutCookies)
	}
}
