package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
)

func TestNewHumaAPI_DocsDisabledHidesOpenAPIAndSchemas(t *testing.T) {
	r := chi.NewRouter()
	_ = NewHumaAPI(r, "Test API", "1.0.0", "/api/v1/test", false)

	for _, path := range []string{
		"/api/v1/test/docs",
		"/api/v1/test/openapi.json",
		"/api/v1/test/openapi.yaml",
		"/api/v1/test/schemas/ErrorModel.json",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s when docs disabled, got %d", path, rec.Code)
		}
	}
}

func TestNewHumaAPI_Scrubs500Errors(t *testing.T) {
	r := chi.NewRouter()
	h := NewHumaAPI(r, "Test API", "1.0.0", "/api/v1/test", false)

	huma.Register(h, huma.Operation{
		OperationID: "fail500",
		Method:      http.MethodGet,
		Path:        "/api/v1/test/fail",
	}, func(_ context.Context, _ *struct{}) (*struct{}, error) {
		return nil, huma.Error500InternalServerError("internal server error", errors.New("SQLSTATE 42P01 relation secret_table does not exist"))
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/test/fail", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "SQLSTATE") || strings.Contains(body, "secret_table") {
		t.Fatalf("500 response leaked internal error details: %s", body)
	}
}
