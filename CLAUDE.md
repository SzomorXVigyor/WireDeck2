# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

WireDeck2 is a multi-site industrial remote-access platform: per-site WireGuard tunnels, browser VNC, Modbus dashboards with history and alarms. One Go module (`wiredeck`, Go 1.26.11) holds four service binaries plus shared `pkg/`; the UI is a Vue 3 SPA in `frontend/`.

## Which docs to trust

- `deploy/PRODUCTION.md`, `DESIGN.md`, and the code are current. Read `deploy/PRODUCTION.md` for anything about environments, env vars, and orchestrator nodes, and `DESIGN.md` for all frontend UI layout, component, typography, color, and modal conventions.
- `docs/ARCHITECTURE.md` (v2.2) is still the authority for boundaries and contracts (roles, network segmentation, dual-port APIs, K8s seams, alarm/history semantics) and `docs/k8s-host.md` for the seams. Consult both before changing a boundary. But ARCHITECTURE.md predates several things that now exist, so do not "fix" code to match it on these points:
  - Managed VPN (WireGate VPN server containers, `site_vpn_servers`/`site_vpn_peers`, MikroTik export) contradicts D1/D3 ("WireGuard server is external", "no end-user VPN configs").
  - Valkey is in use (D4 says "no Redis"); runner/site runtime status moved out of Postgres into Valkey.
  - Multi-node orchestrators (`vpn_nodes`, `docker-compose.node.yml`).
  - Audit log tables (`vnc_sessions`, `webview_write_audits`) contradict D16 ("No audit log table in v1"); user emails live solely in `platform_iam.users` and are resolved on read.
  - Its repo layout lists files that do not exist (`docs/RUNBOOK.md`, `deploy/docker-compose.yml`, `deploy/nginx/`, per-service release workflows). Operator routes are `/operator/*`, not `/admin/targets`.
- `docs/build-arch.md` is the historical planning document (mentions Go 1.27, Prisma, `SITE_ADMIN`). Not a reference for current behaviour.
- `docs/KNOWN_ISSUES.md` lists accepted, unfixed edge case bugs. Read it before an audit, so they are not reported again.
- `docs/legal/` is gitignored.

## Commands

Go (run from the repo root; tests are pure unit tests and need no database or running stack):

```sh
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...
go test -race ./pkg/... ./services/...                    # what CI runs
go test ./pkg/wireguard -run TestName -v                  # single test
CGO_ENABLED=0 go build -o /tmp/core-iam ./services/core-iam   # never leave binaries in the repo
```

Frontend (pnpm 10, Node 24; there is no lint script and there are no frontend tests):

```sh
cd frontend
pnpm install --frozen-lockfile
pnpm dev          # Vite on :5173, proxies /api (incl. WebSockets) to VITE_API_TARGET, default http://127.0.0.1:8080
pnpm i18n:check   # verifies 1:1 key & placeholder parity across all locales in src/locales/
pnpm type-check   # vue-tsc --noEmit (the CI gate)
pnpm build        # type-check + vite build
```

Local stack (builds every image from source; plain HTTP):

```sh
cp deploy/.env.local.example deploy/.env.local     # then fill in the keys, see deploy/PRODUCTION.md step 4
docker compose -f deploy/docker-compose.local.yml --env-file deploy/.env.local up -d --build
docker compose -f deploy/docker-compose.local.yml --env-file deploy/.env.local up -d --build core-iam   # rebuild one service
```

- App: `http://localhost:8080` (login with `INIT_ADMIN_EMAIL` / `INIT_ADMIN_PASSWORD` from the env file). Mailpit inbox for invite/reset mails: `http://localhost:18025`.
- OpenAPI per service when `ENABLE_OPENAPI_DOCS=true`: `/api/v1/{iam,webview,vnc}/openapi.json` and `/docs`.
- Database ports are not published. Use `docker exec -it wiredeck-local-postgres-oltp psql -U postgres wiredeck_oltp` (TSDB: `wiredeck-local-postgres-tsdb`, db `wiredeck_history`).

CI is `.github/workflows/publish-containers.yml`: `go test -race`, `pnpm type-check`, then builds 7 images; pushes to `main` publish them to `ghcr.io/<owner>/wiredeck2/<name>` and create a GitHub release. Versions are `vYY.MM-DDhhmm` (UTC), injected with `-ldflags "-X wiredeck/pkg/version.Version=..."`.

## Architecture

### Services

| Binary | Public `:8080` (Traefik prefix) | Role |
|---|---|---|
| `services/core-iam` | `/api/v1/iam` | Users, invites, sessions, RS256 JWT + JWKS, sites, memberships, node registry, managed-VPN control plane (keys, peers, IP plan, `.conf` / MikroTik `.rsc` rendering). The "Main Server". |
| `services/webview-engine` | `/api/v1/webview` | Modbus polling through the site tunnel, live WebSocket, register writes, TimescaleDB history, alarm engine. Single replica. |
| `services/webvnc-proxy` | `/api/v1/vnc` | noVNC WebSocket bridge with server-side RFB auth; VNC target CRUD. |
| `services/runner-orchestrator` | none | Node agent and sole Docker-socket holder. Spawns and reconciles `site-runner-<siteId>` (WireRelay) and `site-vpn-<siteId>` (WireGate) containers. |

Every HTTP service follows the same dual-port shape: `:8080` is the Huma v2 public API, `:8081` is a plain chi router carrying unauthenticated `/healthz`, `/readyz`, `/metrics` plus `/internal/*` behind `auth.RequireInternalToken`. Each binary's `-healthcheck` flag is its container healthcheck. In `core-iam` and `webview-engine`, `public.go` and `service.go` hold router/middleware/`mapError` and service struct/config/sentinels respectively, while routes and business logic are split into domain files (`public_*.go`, `auth.go`, `sites.go`, `vpn_*.go`, `devices.go`, `dashboards.go`, etc.).

### Request authorization

- `core-iam` issues a 15 minute RS256 access token (claims `sub`, `email`, `adm`) and a rotating `wd2_refresh` HttpOnly cookie scoped to `/api/v1/iam/auth`. The other services verify tokens against the JWKS URL (`pkg/auth`).
- Platform Admin is decided from the token's `adm` claim alone. Site roles are never in the token: `core-iam` reads `site_memberships`, while `webview-engine` and `webvnc-proxy` call `GET core-iam:8081/internal/sites/{id}/authz?user_id=` through the shared `pkg/sitecache` package, which caches the answer (role, site flags, `lanSubnets`) in Valkey for 30 s. The same package polls `/internal/sites/runtime-state` and resolves a site's runner address and token via `/internal/sites/{id}/runner-auth`.
- In `core-iam`, service-layer errors reach the client through `httpapi.mapError`: only the sentinel errors in `service/service.go` (`ErrNotFound`, `ErrConflict`, `ErrForbidden`, ...) get a proper status and validation errors (`api.NewValidationError`) a 422; anything else is logged and returned as a generic 500. Wrap a sentinel when adding failure paths.

### Sites, VPN modes, and orchestrator nodes

- A site is either `EXTERNAL` (admin uploads a WireGuard client conf; `pkg/wireguard.ParseAndNormalize` validates, strips, narrows `AllowedIPs`, rejects overlap with `RESERVED_CIDRS`, and returns a typed catch-all error the API maps to `CATCHALL_ALLOWED_IPS`) or `MANAGED` (the platform hosts the WireGuard server). In both cases the WireRelay runner's client conf is stored AES-GCM encrypted in `sites.wireguard_conf_encrypted` and `wireguard_meta.lanSubnets` is what device and VNC target hosts are validated against (`wireguard.ContainsHost`; skipped when `DEV_DIRECT_DIAL` is on).
- Managed sites use one `/16` with a fixed plan from `pkg/wireguard/keygen.go`: `.0.1` server, `.0.2` hidden `SYSTEM_RELAY` (the site's own WireRelay runner), `.0.3` hidden `SYSTEM_ADMIN`, `.0.10-.0.254` `USER`, `.1.x` `MANAGEMENT`, `.2.1` and up `SITE`. Peer types are exactly `SYSTEM_RELAY`, `SYSTEM_ADMIN`, `USER`, `MANAGEMENT`, `SITE` (no aliases). `MANAGEMENT`/`SITE` peers have a `config_format` of `MIKROTIK` (RouterOS `.rsc`, with extra `wgN` interfaces as child peers via `parent_peer_id`) or `WIREGUARD` (plain `.conf`).
- Every `runner-orchestrator` is a node. It self-registers by heartbeat (`POST /internal/nodes/heartbeat`); its env vars are authoritative for name, label, hosts, port ranges and capabilities, and the admin API can only freeze or remove a node. Liveness is a Valkey key, not a DB column.
- Control flow is push plus pull: `core-iam` pushes changes to the owning node's `api_url` (`/runners/{siteId}`, `/vpn-servers/{siteId}`, `/vpn-servers/{siteId}/peers`), and each node periodically pulls its desired state (`/internal/nodes/{name}/runners/desired`, `/internal/vpn-nodes/{name}/desired`) to converge after missed pushes. Create, peer and key-rotation paths report a failed push as a `warnings` entry in the response instead of failing the request.
- Placement is two independent choices per site: the VPN server node (`site_vpn_servers.node_id` + UDP `listen_port`) and the tunnel node (`sites.tunnel_node_id` + `tunnel_grpc_port`). Ports and peer IPs are allocated inside a transaction holding `FOR UPDATE` on the node or server row, with unique indexes as the backstop. When both are the same node the relay dials `site-vpn-<siteId>:51820` over Docker DNS; otherwise it dials the VPN node's access host and listen port.
- Site lifecycle fans out from `core-iam`: runner sync to the tunnel node, `POST /internal/sites/{id}/drain` and `DELETE /internal/sites/{id}/data` on `webview-engine` and `webvnc-proxy`. These calls are best-effort. Site delete removes the row first and runs the remote cleanup in the background; what it misses converges (nodes remove containers absent from their desired state, and both services sweep data of unknown sites hourly through `pkg/sitesweep`).
- MikroTik router management (version read, update channel, check for updates, install or downgrade) goes `core-iam` -> `POST /runners/{siteId}/routeros/rest` on the site's tunnel node -> the runner's `TunnelStream` (`pkg/wirerelay.OpenTCPStream`) -> the router's RouterOS REST API on HTTP port 80. The orchestrator route is a generic REST executor; all RouterOS meaning lives in `services/core-iam/internal/service/router.go`. The router logs in a dedicated `wiredeck` user that the last section of the generated `.rsc` (`pkg/wireguard/mikrotik_templates/05-service-access.txt`) creates, restricted to the site's `.0.2` relay address; its password is `VPNPeerSecrets.ServicePassword`, generated on first render of a primary router peer. Routers are RouterOS 7.20+ before provisioning.

### Where state lives

- Postgres OLTP: one role and one schema per service (`platform_iam`, `platform_runners`, `platform_webvnc`, `platform_webview`). Each role's `search_path` is pinned to its schema, so migrations and queries use unqualified table names. `db/oltp` only bootstraps schemas and roles; tables come from goose migrations embedded in `services/<svc>/migrations`, applied at service start.
- Valkey: all ephemeral runtime state and caches (runner and VPN runtime, node heartbeats, authz cache, WS tickets, pending alarms). `pkg/valkey/keys.go` is the single registry of key names and TTLs; add new keys there. Site `status` / handshake fields are hydrated from Valkey at read time, they are not columns.
- TimescaleDB: sensor history only, reached through `HistoryStore`; schema lives in `db/tsdb/sql`.

### Frontend

Three route trees in `src/router/index.ts`, each with its own layout and module folder: operator (`/sites/:siteId/...`), site operator (`/sites/:siteId/manage/...`, lazy), platform admin (`/admin/...`, lazy). All HTTP goes through `src/services/api.ts`. `src/types/*.ts` are hand-written mirrors of the Go DTOs (no generated client), and Huma rejects unknown request fields with 422, so change both sides together.

## Operational Context & Development Mentality

- **Scale & concurrency:** WireDeck2 is a small-scale deployment with relatively few operator users; simultaneous edits to the same setting or parameter by multiple operators are very rare. Prefer clean, zero-migration backend hygiene (`RunInTx` + `FOR UPDATE`, updating only changed columns, atomic conditional SQL updates, Postgres advisory locks for quotas) over heavy optimistic-locking machinery (version columns, `If-Match` headers, conflict-merge UI flows) unless genuinely needed.
- **Threat model:** Site Operators generally come from trusted close contracts (not expected to mount deliberate attacks), whereas Site Members and external/network inputs **may** be untrusted or malicious. Even so, maintain a high bar for security, authorization boundaries, and data integrity across all layers, and defend the system against deliberate member abuse. For accidental operational occurrences (double-clicks, partial failures, race conditions, misconfigurations) use the bug triage bar below.
- **Bug triage bar (audits, reviews, fixes):** The goal is simple, well working and safe code, not aerospace or nuclear grade edge case handling. Judge every finding by how often it really happens and what it does:
  - **Fix or propose a fix:** severity above Low that happens in normal use, not only rarely or occasionally.
  - **Known issue, do not fix:** needs a very specific edge case (mostly a network or load problem), but the effect cannot be undone, or something is edited or deleted unexpectedly. Mention it briefly and add it to `docs/KNOWN_ISSUES.md`. Fix it only when asked.
  - **Ignore, do not report:** Low severity, or a rare or occasional edge case whose effect is harmless or easy to undo. Example: on a slow connection the user clicks a button twice and the second response is an error message. That is well handled.
  - Do not add code, retries, locks or UI states for the last two groups. An attacker can trigger an "edge case" on purpose, so security and authorization flaws are judged by the threat model above, not by how rare they are.

## Non-Negotiable Architectural Rules

1. **100% Schema-Validated HTTP + OpenAPI 3.1:** Every public route uses Huma v2 typed input/output structs (`additionalProperties: false`). Never bypass schema validation with raw `json.NewDecoder` on public endpoints.
2. **Strict 3-Role Separation (`Platform Admin`, `Site Operator`, `Site Member`):** Platform Admin routes live exclusively under `/api/v1/iam/admin/*` (`humaPlatformAdminMiddleware` - sole owner of site provisioning/deletion, physical site `vnc_enabled`/`webview_enabled` flags, site limits, WireGuard server/client configs, VPN peer lifecycle, nodes, runners, global users). Site Operator routes live under `/api/v1/*/sites/{siteId}/operator/*` (`humaSiteOperatorMiddleware` in `core-iam`, `humaSiteAuthzMiddleware` in the other services - site renaming, site member invites as `SITE_MEMBER`, full sub-site lifecycle within parent site limits and service flags, VNC edge points, WebView pages/elements/history/alarms, non-system VPN peer viewing, renaming/notes, enabling/disabling, and `.conf`/`.rsc` config downloads). There are no per-member policies: a Site Member may read, write writable registers and acknowledge alarms; limits are per resource (a register's access mode, a VNC target's access mode). Internal routes live on `:8081/internal/*` (`INTERNAL_API_TOKEN`, never routed by Traefik).
3. **Network & Key Boundaries:** Site runners and site VPN servers live ONLY on the runners network. `WG_CONF_ENCRYPTION_KEY` is exclusive to `core-iam`; `VNC_PASSWORD_ENCRYPTION_KEY` is exclusive to `webvnc-proxy`.
4. **Database Boundaries:** Each OLTP service connects as its own Postgres role owning only its own schema. Cross-domain data goes via `:8081` internal HTTP APIs. Time-series history always goes through `HistoryStore` on the dedicated TimescaleDB instance.
5. **K8s Seams:** Never leak Docker container IDs, host paths, or localhost URLs across service boundaries. Runners are named `site-runner-<site_id>` and listen on `:9000`; consumers obtain the dial address and per-runner token from `core-iam` (`/internal/sites/{id}/runner-auth`) rather than constructing it.
6. **UI Guidelines & Localization (`vue-i18n`):** Follow `DESIGN.md` for all UI surfaces, modals, tables, and form controls, plus these mandatory rules:
   - Never use em-dash, en-dash, or other unicode line characters in UI copy (only ASCII `-` and `_` are allowed).
   - Platform Admin site service enable/disable controls must use a dynamic list-based view (not hardcoded checkboxes) so new services can be added cleanly.
   - No native `<select>` elements; use `components/CustomSelect.vue`.
   - **Always use i18n dictionary resources:** Never hardcode user-facing UI text in `.vue` templates or frontend `.ts` modules. Add every new or updated text resource to **all** supported language dictionaries under `frontend/src/locales/<lang>/<namespace>.json` (currently `en` and `hu`, across `common`, `auth`, `nav`, `operator`, `siteAdmin`, `platformAdmin`), register new namespaces in `frontend/src/locales/index.ts` (eager EN, lazy chunk for non-EN), and run `pnpm --dir frontend run i18n:check`.
   - Never put raw `@` in `vue-i18n` JSON values (escape as `{'@'}` or keep email placeholders literal in templates), and never translate technical/industrial terms (`WireDeck`, `WireGuard`, `Modbus`, `WebVNC`, `WebView`, `Runner`, `RouterOS`, `MikroTik`, `CIDR`, `MTU`, `SITE_MEMBER`, `SITE_OPERATOR`, etc.).
   - In Hungarian (`hu`), use idiomatic sentence structure, polite `Ön` register, and `Adatpanel` / `adatpanel` (never `Műszerfal`).
   - Never mention Platform Admins, the Platform Admin console, or internal service names (`MailGopher`, `Valkey`, `WireRelay`, `WireGate`, etc.) in copy visible to Site Members or Site Operators.
   - **Full-width main views & mobile hygiene:** Always use full horizontal width (`w-full space-y-5 sm:space-y-6`) in page roots (never `mx-auto max-w-*`), match standard header/card padding (`p-4 sm:p-5`), and hide manual Refresh buttons below the desktop shell (`hidden lg:inline-flex`).

## Gotchas

- `proto/wirerelay/v1/wirerelay.proto` is behind the committed generated code in `pkg/wirerelay/v1` (it lacks the `Configure` and `GetStats` RPCs the orchestrator calls). The source of truth is the sibling `WireRelay` repo's proto. Do not regenerate from the local file without syncing it first.
- The runner image (`RUNNER_IMAGE` / `WIRERELAY_IMAGE_URL`), VPN server agent image (`WIREGATE_IMAGE` / `WIREGATE_IMAGE_URL`), and MailGopher come from sibling repos, not from this one.
- Goose migrations containing `DO $$ ... $$;` blocks need `-- +goose StatementBegin` / `-- +goose StatementEnd` around them. Never edit an applied migration. In `db/tsdb/sql`, files with TimescaleDB policy or continuous-aggregate DDL need `-- NO_TRANSACTION` on line 1.
- Node addressing uses `access_host` (how other nodes reach it) and `public_host` (what goes into client configs). Every site has a non-null `tunnel_node_id` + `tunnel_grpc_port`; there is no `ORCHESTRATOR_URL` fallback.
- Each service started from a squashed `00001_init.sql`; add schema changes as new `0000N_*.sql` files and never edit applied migrations.
- Configuration is environment variables only, read through `pkg/env` (`Get`, `Must`, `Bool`, `Int`, `Duration`). When a service reads a new variable, add it to the compose files and the matching `deploy/.env.*.example`.
