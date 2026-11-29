package api

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

var installErrorScrubberOnce sync.Once

func installHuma500Scrubber() {
	installErrorScrubberOnce.Do(func() {
		orig := huma.NewError
		huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
			if status >= http.StatusInternalServerError {
				if len(errs) > 0 {
					slog.Error("http_internal_error", "status", status, "detail", msg, "errors", errs)
				}
				detail := msg
				if detail == "" {
					detail = http.StatusText(status)
				}
				return &huma.ErrorModel{
					Status: status,
					Title:  http.StatusText(status),
					Detail: detail,
				}
			}
			return orig(status, msg, errs...)
		}
	})
}

// NewHumaAPI creates a Huma v2 API backed by chi with strict JSON Schema validation,
// OpenAPI 3.1 metadata, BearerAuth security scheme, and optional Swagger/Scalar UI.
func NewHumaAPI(r chi.Router, title, version, basePath string, enableDocs bool) huma.API {
	installHuma500Scrubber()

	cfg := huma.DefaultConfig(title, version)
	if enableDocs {
		cfg.OpenAPIPath = strings.TrimRight(basePath, "/") + "/openapi"
		cfg.SchemasPath = strings.TrimRight(basePath, "/") + "/schemas"
		cfg.DocsPath = strings.TrimRight(basePath, "/") + "/docs"
	} else {
		cfg.OpenAPIPath = ""
		cfg.SchemasPath = ""
		cfg.DocsPath = ""
	}
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"BearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "RS256 access token issued by core-iam",
		},
	}
	return humachi.New(r, cfg)
}

// ResolveSubnetIP returns the first local interface IP inside subnetCIDR (or "127.0.0.1" when subnetCIDR is empty).
func ResolveSubnetIP(subnetCIDR string) (string, error) {
	if strings.TrimSpace(subnetCIDR) == "" {
		return "127.0.0.1", nil
	}
	pfx, err := netip.ParsePrefix(strings.TrimSpace(subnetCIDR))
	if err != nil {
		return "", fmt.Errorf("parse BIND_SUBNET %q: %w", subnetCIDR, err)
	}
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return "", fmt.Errorf("list interface addrs: %w", err)
	}
	for _, a := range ifaces {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		nip, ok := netip.AddrFromSlice(ipNet.IP)
		if !ok {
			continue
		}
		nip = nip.Unmap()
		if pfx.Contains(nip) {
			return nip.String(), nil
		}
	}
	return "", fmt.Errorf("no local network interface found inside BIND_SUBNET %s", subnetCIDR)
}

// ListenOnSubnet resolves the local interface IP inside subnetCIDR and binds addr's port
// strictly on that IP (so dual-homed services on wiredeck-runners never expose HTTP APIs
// to tenant containers). If subnetCIDR is empty, falls back to binding addr directly.
func ListenOnSubnet(addr, subnetCIDR string) (net.Listener, error) {
	if strings.TrimSpace(subnetCIDR) == "" {
		return net.Listen("tcp", addr)
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("parse listen addr %q: %w", addr, err)
	}
	ip, err := ResolveSubnetIP(subnetCIDR)
	if err != nil {
		return nil, err
	}
	return net.Listen("tcp", net.JoinHostPort(ip, port))
}
