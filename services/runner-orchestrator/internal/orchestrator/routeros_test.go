package orchestrator

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"wiredeck/pkg/internalclient"
)

// serveOnce answers exactly one HTTP request on conn with the given raw response and
// reports the request it saw.
func serveOnce(t *testing.T, conn net.Conn, rawResponse string) <-chan *http.Request {
	t.Helper()
	seen := make(chan *http.Request, 1)
	go func() {
		defer conn.Close()
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			seen <- nil
			return
		}
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(strings.NewReader(string(body)))
		seen <- req
		_, _ = io.WriteString(conn, rawResponse)
	}()
	return seen
}

func TestDoREST(t *testing.T) {
	t.Run("GET with basic auth returns status and JSON body", func(t *testing.T) {
		client, server := net.Pipe()
		seen := serveOnce(t, server, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 20\r\n\r\n{\"version\":\"7.20.1\"}")
		res := doREST(client, "172.24.1.1:80", "wiredeck", "s3cret", internalclient.RouterRESTCall{Method: "GET", Path: "/rest/system/resource"})
		req := <-seen
		if req == nil {
			t.Fatal("server did not receive a parsable request")
		}
		user, pass, ok := req.BasicAuth()
		if !ok || user != "wiredeck" || pass != "s3cret" {
			t.Fatalf("basic auth not sent correctly: %q %q %v", user, pass, ok)
		}
		if req.URL.Path != "/rest/system/resource" || req.Host != "172.24.1.1:80" || !req.Close {
			t.Fatalf("unexpected request line: path=%q host=%q close=%v", req.URL.Path, req.Host, req.Close)
		}
		if res.Error != "" || res.Status != 200 {
			t.Fatalf("unexpected result: %+v", res)
		}
		var body map[string]string
		if err := json.Unmarshal(res.Body, &body); err != nil || body["version"] != "7.20.1" {
			t.Fatalf("unexpected body %s (%v)", res.Body, err)
		}
	})

	t.Run("POST sends the JSON body", func(t *testing.T) {
		client, server := net.Pipe()
		seen := serveOnce(t, server, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[]")
		res := doREST(client, "172.24.1.1:80", "u", "p", internalclient.RouterRESTCall{Method: "POST", Path: "/rest/execute", Body: json.RawMessage(`{"script":"x"}`)})
		req := <-seen
		got, _ := io.ReadAll(req.Body)
		if req.Method != "POST" || string(got) != `{"script":"x"}` || req.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected POST: %s %q %q", req.Method, got, req.Header.Get("Content-Type"))
		}
		if res.Status != 200 || string(res.Body) != "[]" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("router 401 is data, not an error", func(t *testing.T) {
		client, server := net.Pipe()
		serveOnce(t, server, "HTTP/1.1 401 Unauthorized\r\nContent-Length: 39\r\n\r\n{\"error\":401,\"message\":\"Unauthorized\"}\n")
		res := doREST(client, "h:80", "u", "bad", internalclient.RouterRESTCall{Method: "GET", Path: "/rest/system/identity"})
		if res.Error != "" || res.Status != 401 {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("non-JSON body is dropped", func(t *testing.T) {
		client, server := net.Pipe()
		serveOnce(t, server, "HTTP/1.1 404 Not Found\r\nContent-Length: 15\r\n\r\n<html>no</html>")
		res := doREST(client, "h:80", "u", "p", internalclient.RouterRESTCall{Method: "GET", Path: "/rest/nope"})
		if res.Status != 404 || res.Body != nil || res.Error != "" {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("truncated response is a transport error", func(t *testing.T) {
		client, server := net.Pipe()
		serveOnce(t, server, "HTTP/1.1 200 OK\r\nContent-Length: 500\r\n\r\n{\"partial\":")
		res := doREST(client, "h:80", "u", "p", internalclient.RouterRESTCall{Method: "GET", Path: "/rest/system/resource"})
		if res.Error == "" {
			t.Fatalf("expected a transport error, got %+v", res)
		}
	})

	t.Run("connection closed before any response", func(t *testing.T) {
		client, server := net.Pipe()
		serveOnce(t, server, "")
		res := doREST(client, "h:80", "u", "p", internalclient.RouterRESTCall{Method: "GET", Path: "/rest/system/resource"})
		if res.Error == "" || res.Status != 0 {
			t.Fatalf("expected a transport error, got %+v", res)
		}
	})
}
