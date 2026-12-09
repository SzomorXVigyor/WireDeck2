package backend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/docker/docker/client"
)

// Docker answers a failed pull with HTTP 200 and an errorDetail inside the JSON stream. EnsureImage must
// report that as a failure, or Ensure would tear down the running runner before discovering the image is absent.
func TestEnsureImageReportsInStreamPullError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/json"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such image"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/images/create"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"Pulling from wirerelay"}` + "\n" +
				`{"errorDetail":{"message":"manifest unknown"},"error":"manifest unknown"}` + "\n"))
		default:
			t.Errorf("unexpected docker API call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer srv.Close()

	cli, err := client.NewClientWithOpts(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithVersion("1.47"))
	if err != nil {
		t.Fatal(err)
	}
	d := &DockerBackend{cli: cli}

	err = d.EnsureImage(context.Background(), "ghcr.io/example/wirerelay:missing")
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("expected in-stream pull error to surface, got %v", err)
	}
}
