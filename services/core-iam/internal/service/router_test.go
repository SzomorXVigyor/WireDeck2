package service

import (
	"encoding/json"
	"strings"
	"testing"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
)

func restOK(body string) internalclient.RouterRESTResult {
	return internalclient.RouterRESTResult{Status: 200, Body: json.RawMessage(body)}
}

func TestBuildRouterInfo(t *testing.T) {
	// Typical RouterOS 7 REST answers: every value is a string.
	info := buildRouterInfo([]internalclient.RouterRESTResult{
		restOK(`{"version":"7.20.1 (stable)","board-name":"hAP lite","architecture-name":"smips","uptime":"1w2d3h4m5s","free-hdd-space":"7340032","total-hdd-space":"16777216"}`),
		restOK(`{"name":"MikroTik remoteconnect.hu"}`),
		restOK(`{"channel":"stable","installed-version":"7.20.1","latest-version":"7.21","status":"New version is available"}`),
	})
	if info.Version != "7.20.1 (stable)" || info.BoardName != "hAP lite" || info.Architecture != "smips" || info.Uptime != "1w2d3h4m5s" {
		t.Fatalf("resource fields not mapped: %+v", info)
	}
	if info.FreeHddSpace != 7340032 || info.TotalHddSpace != 16777216 {
		t.Fatalf("storage not parsed: %+v", info)
	}
	if info.Identity != "MikroTik remoteconnect.hu" || info.Channel != "stable" || info.InstalledVersion != "7.20.1" || info.LatestVersion != "7.21" {
		t.Fatalf("identity/update fields not mapped: %+v", info)
	}
	if !info.UpdateAvailable || info.UpdateStatus != "New version is available" {
		t.Fatalf("expected an available update: %+v", info)
	}

	// Up to date: same installed and latest version.
	upToDate := buildRouterInfo([]internalclient.RouterRESTResult{restOK(`{}`), restOK(`{}`),
		restOK(`{"installed-version":"7.21","latest-version":"7.21","status":"System is already up to date"}`)})
	if upToDate.UpdateAvailable {
		t.Fatalf("no update expected when versions match: %+v", upToDate)
	}

	// Never checked: no latest-version key at all.
	unchecked := buildRouterInfo([]internalclient.RouterRESTResult{restOK(`{}`), restOK(`{}`), restOK(`{"installed-version":"7.20.1"}`)})
	if unchecked.UpdateAvailable || unchecked.LatestVersion != "" {
		t.Fatalf("no update expected before a check: %+v", unchecked)
	}

	// Tolerance: list-shaped body (last entry wins), numeric values, missing and empty results.
	odd := buildRouterInfo([]internalclient.RouterRESTResult{
		restOK(`{"version":"7.22","free-hdd-space":7340032}`),
		{Status: 200},
		restOK(`[{"status":"finding out latest version..."},{"installed-version":"7.22","latest-version":"7.23","status":"New version is available"}]`),
	})
	if odd.Version != "7.22" || odd.FreeHddSpace != 7340032 || odd.Identity != "" || odd.LatestVersion != "7.23" || !odd.UpdateAvailable {
		t.Fatalf("tolerant parsing failed: %+v", odd)
	}
	if empty := buildRouterInfo(nil); empty != (RouterInfoView{}) {
		t.Fatalf("expected a zero view for no results, got %+v", empty)
	}
}

func TestCompareRouterVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"7.24.7", "7.25.2", -1}, // long-term behind stable: the downgrade case
		{"7.25.2", "7.24.7", 1},
		{"7.25.2", "7.25.2", 0},
		{"7.21", "7.20.8", 1},
		{"7.21", "7.21.0", 0},
		{"7.9", "7.20", -1}, // numeric, not string, comparison
		{"7.26beta8", "7.25.2", 1},
		{"7.26beta8", "7.26", -1},
		{"7.26beta8", "7.26rc1", -1},
		{"7.26rc2", "7.26rc10", -1},
		{"7.20.8 (long-term)", "7.20.8", 0},
	} {
		got, ok := compareRouterVersions(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Errorf("compareRouterVersions(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, ok, tc.want)
		}
	}
	for _, bad := range []string{"", "latest", "v7"} {
		if _, ok := compareRouterVersions(bad, "7.25.2"); ok {
			t.Errorf("compareRouterVersions(%q, ...) must report not-ok", bad)
		}
	}

	// As seen on a real router: installed 7.25.2 from stable, channel switched to long-term.
	down := buildRouterInfo([]internalclient.RouterRESTResult{restOK(`{}`), restOK(`{}`),
		restOK(`{"channel":"long-term","installed-version":"7.25.2","latest-version":"7.24.7","status":"New version is available"}`)})
	if !down.UpdateAvailable || !down.UpdateIsDowngrade {
		t.Fatalf("expected an available downgrade: %+v", down)
	}
	upgrade := buildRouterInfo([]internalclient.RouterRESTResult{restOK(`{}`), restOK(`{}`),
		restOK(`{"channel":"development","installed-version":"7.25.2","latest-version":"7.26beta8","status":"New version is available"}`)})
	if !upgrade.UpdateAvailable || upgrade.UpdateIsDowngrade {
		t.Fatalf("a newer beta is an upgrade, not a downgrade: %+v", upgrade)
	}
}

func TestRouterUpdateInProgress(t *testing.T) {
	for status, want := range map[string]bool{
		"calculating download size...":                   true,
		"Downloaded 45% (12.3MiB)":                       true,
		"Downloading...":                                 true,
		"Downloaded, please reboot router to upgrade it": false,
		"New version is available":                       false,
		"System is already up to date":                   false,
		"":                                               false,
	} {
		if got := routerUpdateInProgress(status); got != want {
			t.Errorf("routerUpdateInProgress(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestRouterCallError(t *testing.T) {
	if err := routerCallError(restOK(`{}`)); err != nil {
		t.Fatalf("2xx must not be an error: %v", err)
	}
	err := routerCallError(internalclient.RouterRESTResult{Status: 400, Body: json.RawMessage(`{"error":400,"message":"Bad Request","detail":"no such command"}`)})
	if err == nil || !api.IsValidationError(err) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "400") || !strings.Contains(msg, "Bad Request no such command") {
		t.Fatalf("router message not surfaced: %q", msg)
	}
	// No JSON body: fall back to the HTTP status text, and clip very long router messages.
	if msg := routerCallError(internalclient.RouterRESTResult{Status: 500}).Error(); !strings.Contains(msg, "Internal Server Error") {
		t.Fatalf("expected status text fallback, got %q", msg)
	}
	long := routerCallError(internalclient.RouterRESTResult{Status: 400, Body: json.RawMessage(`{"message":"` + strings.Repeat("x", 500) + `"}`)}).Error()
	if len(long) > 280 {
		t.Fatalf("router message not clipped (len %d)", len(long))
	}
}
