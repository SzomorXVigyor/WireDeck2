# WireDeck2 - Remaining Audit Items (Filtered)

**Source Audit:** [`docs/AUDIT-2026-11-29.md`](./AUDIT-2026-11-29.md)  
**Filtered Date:** 2026-11-29  
**Baseline Branch:** `feat/wireguard-orchestrator`

---

## Completed Items (Excluded Below)

- **P0:** `P0-01`
- **P1:** `P1-01`, `P1-02`, `P1-04`, `P1-05`, `P1-06`, `P1-07`, `P1-08`, `P1-09`, `P1-10`, `P1-11`
- **P2 Auth / Session:** `P2-A1`, `P2-A2`, `P2-A3`, `P2-A4`, `P2-A5`
- **P2 WebView Engine:** `P2-W1` .. `P2-W12`
- **P2 WebVNC Proxy:** `P2-V1`, `P2-V2`, `P2-V3`
- **P2 Shared Platform:** `P2-S1`, `P2-S2`, `P2-S4`
- **P2 Orchestrator / VPN / WireGate:** `P2-O1` .. `P2-O9` *(wg-agent extracted to standalone `WireGate` repo)*
- **P2 Frontend:** `P2-F1`, `P2-F3`, `P2-F4`

---

## 1. Active Remaining P2 Findings (Frontend - 5 items)

### [P2-F2] Live dashboards show frozen values as `GOOD` when the stream is down
- **Locations:** `frontend/src/stores/webview.ts`, `frontend/src/modules/operator/WebView.vue`
- **Issue:** `connectionState` / `connectionError` are tracked in the store but never rendered; cached samples keep `quality: 'GOOD'` styling after WebSocket close/error; write tiles stay enabled while disconnected; server `pong` frames are ignored with no watchdog for half-open sockets.
- **Suggested Fix:** Mark cached `GOOD` samples as `STALE` on socket close/error, add a `pong` watchdog timer to force-close dead sockets, disable live writes when `connectionState !== 'connected'`, and optionally surface connection state in the dashboard UI.

### [P2-F5] Missing busy guards and destructive confirmations
- **Locations:** `frontend/src/modules/site-admin/SiteWebViewManageView.vue` (+ `DashboardOptionsModal.vue`, `WidgetEditorModal.vue`), `frontend/src/modules/platform-admin/AdminSiteDetailView.vue`, `frontend/src/modules/platform-admin/AdminUsersView.vue`
- **Issue:** Device, register, dashboard, tile/widget, history entry, and alarm-rule save handlers have no in-flight `saving` flag (double-clicking "Add Tile" creates duplicate widgets). `removeMember` (`AdminSiteDetailView.vue`) and `resendInvite` (`AdminUsersView.vue`) lack busy guards/confirmations (double resend sends duplicate invite emails).
- **Suggested Fix:** Add an in-flight `saving` ref and disable submit buttons on every modal save handler; route `removeMember` (and optionally `resendInvite`) through `ConfirmActionModal` with an in-flight guard.

### [P2-F6] Frontend auth, export, modal, and alarm edge cases
- **Locations:** `frontend/src/services/api.ts`, `frontend/src/stores/auth.ts`, `frontend/src/modules/operator/HistoryView.vue`, `frontend/src/modules/platform-admin/AdminSitesView.vue`, `frontend/src/modules/operator/AlarmCenterView.vue`
- **Issues:**
  - Verify wrong-current-password on change-password does not trigger a 401 refresh/retry loop (backend already returns 400; confirm frontend path).
  - Logout rejects on a network error with no redirect and an unhandled rejection.
  - CSV export uses raw `fetch` instead of the API client (bypasses 401 refresh path and can display raw `problem+json`).
  - Create Site silently drops out-of-range MTU/port and retains entered WireGuard config after cancel.
  - Alarm Center lacks a response-sequence guard for overlapping fetches and has a silent 500-row cap.

### [P2-F7] Accessibility gaps
- **Locations:** Frontend forms, modals, `frontend/src/components/CustomSelect.vue`, status badges
- **Issues:**
  - `<label>` elements lack `for` attributes and inputs lack matching `id` / `aria-label`.
  - 11/17 modal overlays lack `role="dialog"`, focus trap/restore, and Escape handling.
  - Icon-only buttons lack accessible names (`aria-label`).
  - `CustomSelect` lacks `aria-controls` / `aria-activedescendant` and stays open on `Tab`.
  - Site status relies on color + `title` attribute only.

### [P2-F8] Frontend/backend contract drift
- **Locations:** `frontend/src/modules/site-admin/SiteVncTargetsView.vue`, `frontend/src/components/StatusBadge.vue`, `frontend/src/types/iam.ts`, site detail/list views
- **Issues:**
  - VNC target host input accepts IPv6 while the backend enforces `format:"ipv4"` (422).
  - `StatusBadge` has no `ERROR` case even though the orchestrator emits `ERROR` (renders grey badge).
  - `lanSubnets` can serialize as `null` and some `.join()` calls are unguarded.
  - `frontend/src/types/iam.ts` still carries legacy `ROUTER_4G` / `MIKROTIK` peer type definitions.
  - Go endpoints with no UI: `GET /iam/me`, `GET /iam/admin/tsdb/usage`, `DELETE /webview/.../member-policies/{userId}`.

---

## 2. Deferred / Skipped Findings (6 items)

| ID | Severity | Summary | Status |
|---|---|---|---|
| **P1-03** | P1 | Single global `INTERNAL_API_TOKEN` shared across all services and remote orchestrator nodes over plain HTTP; `/internal/*` scoped by caller-supplied node name instead of per-node credential. | Deferred (dedicated multi-node security milestone) |
| **P2-S3** | P2 | Plaintext gRPC to WireRelay runners (`insecure.NewCredentials()` in `pkg/wirerelay/client.go`). | Deferred (multi-node / WireRelay TLS milestone) |
| **P2-D1** | P2 | Compose `${VAR:?}` required-variable guards, empty `.env.*.example` secrets, reject `change-me*` placeholders at startup. | Skipped (`P2-D`) |
| **P2-D2** | P2 | Non-root `USER 65532` in Go Dockerfiles, `cap_drop: [ALL]`, `mem_limit`/`cpus`/`pids_limit`, `read_only` on traefik/frontend/postgres, healthchecks on traefik/frontend/mailgopher. *(Note: `net.ipv4.ip_forward=0` on `site-runner` was completed in `P2-O3`.)* | Skipped (`P2-D`) |
| **P2-D3** | P2 | Run `ALTER ROLE ... PASSWORD` on every OLTP/TSDB migrator start outside tracked one-shot SQL files so DB role passwords can be rotated. | Skipped (`P2-D`) |
| **P2-D4** | P2 | CI supply chain hardening: job-scoped permissions, SHA-pinned actions, shell-safe `inputs.version`, avoid partial `:latest` pushes, add `go vet`/`govulncheck`/image scan/SBOM/signing, arm64 builds. | Skipped (`P2-D`) |

---

## 3. Remaining P3 Findings (Low / Polish / Doc Drift)

- **WebSocket `Origin` check disabled:** `InsecureSkipVerify: true` on both WS upgrade routes (`webview-engine`, `webvnc-proxy`); switch to `OriginPatterns`.
- **Service boundary leaks (CLAUDE.md rule 5):** Internal error text in RFB browser failure reason; `RunnerRecord.ContainerID` crossing service boundaries.
- **CSV formula injection:** Prefix `'` on cells starting with `=`, `+`, `-`, `@` in WebView CSV export.
- **Custom Prometheus metrics:** Add application counters/gauges (sessions, polls, handshakes, reconcile errors, heartbeat age, email failures, WS drops) and expose scheduler liveness.
- **At-rest ciphertext AAD / key versioning:** Add AAD and key-id support in `pkg/crypto` to prevent cross-row ciphertext swapping and support key rotation.
- **Table retention policies:** Add retention/pruning for `runner_health_events`, `alarm_events`, and `vnc_sessions`.
- **Database migration nits:** Add missing indexes on `alarm_events(rule_id)`, `alarm_events(register_mapping_id)`, and `widgets(register_mapping_id)`; add partial unique index on `dashboards(site_id) WHERE is_default`; guard goose runs with an advisory lock.
- **TimescaleDB telemetry job:** Disable background telemetry via `timescaledb.telemetry_level=off`.
- **Traefik / nginx / Docker nits:** Traefik access logs record `?ticket=` query strings; staging trusts all RFC1918 for forwarded headers; nginx lacks `server_tokens off`, gzip, and non-root user; missing `.dockerignore`; four Go Dockerfiles lack `-trimpath`.
- **Local defaults & `DEV_DIRECT_DIAL`:** `LOCAL_HTTP_BIND=0.0.0.0` with known default admin password; log a prominent startup warning whenever `DEV_DIRECT_DIAL=true`.
- **Frontend polish:**
  - Toast title dropped for string errors.
  - `Escape` inside graph-series sub-modal closes the entire widget editor.
  - Empty-state flash before initial data load on several views.
  - `toggleFullscreen` throws on iOS Safari.
  - Manage sub-routes lack `requireFlag` route guard (nav-hidden only).
  - Dead code cleanup (`FeaturePlaceholderView`, write-only store fields, unused exports, duplicated `PLATFORM_SERVICES` / `normalizePeerType`).
  - Tree-shake `echarts` (`import * as echarts` produces a ~1.13 MB chunk).
  - Vite dev server binds `0.0.0.0`; no ESLint/Prettier config.
  - Humanize raw internal enum strings in UI copy (`SITE_MEMBER`, `SITE_OPERATOR`, `MODBUS_TCP`, `READ_HOLDING`, raw alarm severity/state, `UNSPECIFIED`, "MailGopher").
  - Remove remaining live-seconds counters in `AdminSiteDetailView` / VPN views outside `HistoryView.vue`.
- **Node lifecycle nits:** Heartbeat update errors ignored; auto-placement ignores node online status; delete-online guard skipped without Valkey; removed node re-registers as active on its next heartbeat.
- **Documentation drift:** Missing `docs/RUNBOOK.md` (backups, restores, key rotation, node ops); outdated sections in `docs/ARCHITECTURE.md` (D5, D22/6.2, runner ports) and `deploy/PRODUCTION.md` (node files/env snippets, restore steps).
