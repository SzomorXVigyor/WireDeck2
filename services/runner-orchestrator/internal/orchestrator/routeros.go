package orchestrator

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wirerelay"
)

var (
	// ErrRunnerUnavailable means the site's runner could not be reached over gRPC.
	ErrRunnerUnavailable = errors.New("site runner is not available")
	// ErrRouterUnreachable means the runner is up but the router refused or did not answer the TCP dial.
	ErrRouterUnreachable = errors.New("router did not accept the connection")
)

const maxRouterRESTBodyBytes = 1 << 20 // 1 MiB

// RouterREST sends REST calls to a router behind the site's tunnel, one tunnel stream per call
// (Connection: close), and returns the router's own HTTP status and JSON body for each.
// The returned error describes the transport only (no runner, runner down, router unreachable,
// deadline); whatever the router answers, including 401, is data in the response.
func (s *Service) RouterREST(ctx context.Context, siteID uuid.UUID, req internalclient.RouterRESTRequest) (*internalclient.RouterRESTResponse, error) {
	if !s.cfg.EnableTunnels {
		return nil, ErrTunnelsDisabled
	}
	runnerAuth, err := s.GetRunnerAuth(ctx, siteID)
	if err != nil {
		return nil, err
	}
	client, err := s.getGRPCClient(siteID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRunnerUnavailable, err)
	}

	out := &internalclient.RouterRESTResponse{Results: make([]internalclient.RouterRESTResult, 0, len(req.Calls))}
	for _, call := range req.Calls {
		stream, err := wirerelay.OpenTCPStream(ctx, client, runnerAuth.AuthToken, req.Host, req.Port)
		if err != nil {
			if len(out.Results) > 0 {
				// Earlier calls already reached the router; report this one as failed and stop.
				out.Results = append(out.Results, internalclient.RouterRESTResult{Error: "connection to the router was lost"})
				break
			}
			switch {
			case errors.Is(err, wirerelay.ErrTargetDial):
				return nil, fmt.Errorf("%w: %v", ErrRouterUnreachable, err)
			case ctx.Err() != nil:
				return nil, ctx.Err()
			default:
				return nil, fmt.Errorf("%w: %v", ErrRunnerUnavailable, err)
			}
		}
		res := doREST(stream, net.JoinHostPort(req.Host, strconv.Itoa(req.Port)), req.Username, req.Password, call)
		_ = stream.Close()
		out.Results = append(out.Results, res)
		// A rejected login will be rejected again: stop instead of piling up failed logins on the router.
		if res.Error != "" || res.Status == http.StatusUnauthorized {
			break
		}
	}
	return out, nil
}

// doREST performs one HTTP/1.1 exchange with basic auth directly on rw (no Transport needed,
// the stream is used for exactly one request).
func doREST(rw io.ReadWriter, hostPort, username, password string, call internalclient.RouterRESTCall) internalclient.RouterRESTResult {
	var body io.Reader
	if len(call.Body) > 0 {
		body = bytes.NewReader(call.Body)
	}
	req, err := http.NewRequest(call.Method, "http://"+hostPort+call.Path, body)
	if err != nil {
		return internalclient.RouterRESTResult{Error: "invalid request: " + err.Error()}
	}
	req.SetBasicAuth(username, password)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Close = true
	if err := req.Write(rw); err != nil {
		return internalclient.RouterRESTResult{Error: "send request: " + err.Error()}
	}
	resp, err := http.ReadResponse(bufio.NewReader(rw), req)
	if err != nil {
		return internalclient.RouterRESTResult{Error: "read response: " + err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRouterRESTBodyBytes+1))
	if err != nil {
		return internalclient.RouterRESTResult{Status: resp.StatusCode, Error: "read response body: " + err.Error()}
	}
	if len(raw) > maxRouterRESTBodyBytes {
		return internalclient.RouterRESTResult{Status: resp.StatusCode, Error: "response body too large"}
	}
	res := internalclient.RouterRESTResult{Status: resp.StatusCode}
	if json.Valid(raw) { // non-JSON bodies (for example an HTML error page) are dropped
		res.Body = raw
	}
	return res
}
