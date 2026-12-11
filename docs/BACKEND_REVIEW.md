# WireDeck2 Backend Review

Date: 2026-12-09, branch `feat/site-limitations` (bb13511). Scope: the Go module (`pkg/`, `services/`, migrations, `db/`, `deploy/`). The frontend is out of scope.

Method: automated tooling (section 6), then a manual read of every service against the five-part checklist (boundaries, dependencies, complexity, clean code, automated validation). Each finding has a `file:line`. Every High finding and most Medium findings were confirmed by reading the code. Items marked *plausible* are reasoned from the code but not reproduced.

---

## 0. TL;DR

The architecture is sound and the complexity is mostly justified by multi-node and future K8s operation. The service boundaries hold: no cross-schema access, no cross-service imports, and `pkg/` never imports `services/`. Huma schema validation covers every public route. Allocation paths lock rows with `FOR UPDATE`. The tooling passes: build, vet, `-race` tests, staticcheck and govulncheck are clean.

The real risks sit in six places:

1. **Trust inside the internal plane.** There is one flat `INTERNAL_API_TOKEN`, every remote orchestrator node holds it, and core-iam does not scope internal routes to the calling node.
2. **Ignored request-body decode errors** on internal routes that delete data.
3. **Races in runner-orchestrator reconcile** that can remove or recreate live runners.
4. **Refresh-token rotation race.**
5. **Three god-functions:** the router builders (2,080, 1,690 and 400 lines).
6. **Test coverage of 3-10%** in exactly the packages that hold the business logic.

The duplicate-key string matching (19 sites) and copy-pasted `main.go` bootstrap are cheap cleanups.

---

## 1. System overview (as built)

```
                 Traefik (:80/:443)
   /api/v1/iam      /api/v1/webview     /api/v1/vnc         SPA
       |                  |                  |
   core-iam  <--:8081--  webview-engine    webvnc-proxy
   (Main Server)  authz/runtime/runner-auth (sitecache, 30 s Valkey cache)
       |  push /runners, /vpn-servers           |                |
       v  pull /internal/nodes/{n}/...desired   | gRPC TunnelStream (WireRelay)
   runner-orchestrator (1 per node, Docker socket)              |
       |-- site-runner-<id>  (WireRelay, :9000) <---------------+
       '-- site-vpn-<id>     (WireGate)
   Postgres OLTP (schema per service)  TimescaleDB (history)  Valkey (ephemeral)
```

| Service | LOC (non-test, approx.) | Public ops | Role |
|---|---|---|---|
| core-iam | ~9.5k | 69 | Identity, JWT/JWKS, sites, portals (sub-sites), limits, node registry, managed-VPN control plane, RouterOS management |
| webview-engine | ~10k | 52 + WS | Modbus scheduler, WS hub, history ingest/query, alarm engine, portals |
| webvnc-proxy | ~2.5k | 8 + WS | Ticketed noVNC bridge, server-side RFB auth, view-only filter |
| runner-orchestrator | ~3.5k | internal only | Node agent: Docker lifecycle for runners and VPN servers, heartbeat, push/pull convergence |
| pkg/ | ~5k | - | auth, api (Huma factory), crypto, db, internalclient, valkey, wireguard, wirerelay, vpnagent, mailgopher, telemetry, k8s |

**Data flow (webview, the hottest path):** `Scheduler` ticks every 250 ms. It polls only mappings that something needs (a WS tab, a history entry or an alarm rule). It starts one `pollDevice` goroutine per due device, with per-device backoff from 1 s to 60 s. `ModbusTCPProvider` reads through a persistent `TunnelStream`. `hub.Publish` sends to WS clients (64-slot buffer, drops when full) and mirrors to Valkey. Two synchronous hooks follow: `alarm.EvaluateSample` and `history.Ingester.Record`, which COPY-flushes every 1 s or 500 rows.

**Control flow (managed VPN):** core-iam allocates the node, port and IPs under `FOR UPDATE`, then pushes to the owning node, best-effort with `warnings`. Each node also pulls desired state every 60 s and converges.

### Is the complexity justified?

| Piece | Verdict |
|---|---|
| Four services + dual-port shape | Justified. The services have different scaling and trust profiles: a VNC bridge, a stateful poller and an identity service. |
| Push + pull convergence | Justified for multi-node. Section 3.2 shows it is also where the bugs are. |
| Valkey | Justified: tickets, liveness, authz cache. But core-iam reads other services' Valkey keys directly, which is a back door around the `:8081` boundary (finding M5). |
| `pkg/k8s` `Leader` (one interface, one no-op, one caller) | Speculative. Leader election cannot apply to a per-node agent. Keep it frozen or inline it. |
| `ownership.Provider` in webview-engine | Same idea, second seam. Pick one. |
| Portal grants tables (`portal_register_writes`, `portal_history_grants`, `portal_alarm_grants`) | Stored and returned but never enforced (finding H5). This is complexity with no behaviour behind it. |

---

## 2. Architecture and boundaries (checklist 1)

| Check | Result |
|---|---|
| Each service owns only its schema | Pass. Role per schema, `search_path` pinned, no cross-schema FKs (an orphan sweep is used instead). |
| Cross-service calls via `pkg/internalclient` with auth and timeouts | Pass. 10-20 s timeouts, `LimitReader` on error bodies, bodies closed. |
| No infra leakage across seams | **Fail.** The Docker `ContainerID` travels orchestrator -> Valkey -> core-iam -> admin UI (`pkg/internalclient/types.go:262`, `core-iam/service.go:2101`). core-iam builds `site-runner-<id>` / `site-vpn-<id>` names itself (`vpn.go:778`, `service.go:2086`). `public_host` defaults to `localhost` (`vpn.go:139`). |
| Handlers do only decode/authz/mapping | Pass. No SQL in handlers anywhere. |
| Service layer independent of `net/http` | Pass. Only method constants and one legal-doc fetch. |
| Adapters behind interfaces | Partial. webview has `history.Store`, `alarm.Repository` and `provider.Provider` as interfaces. core-iam's `IAMService` takes 8 concrete deps and no interfaces, which is the root cause of its 6% coverage. |
| Public route authz | Pass overall. Admin re-checks the DB uncached. Middleware fails closed with 503 when the user state cannot be resolved. |
| Fail-closed on cache or authz outage | Partial. REST fails closed. WS and VNC revalidation **skip on error** (webview `hub.go:578`, VNC `bridge.go:660`), so revocation fails open during a core-iam outage. |
| Key scoping | Pass. `WG_CONF_ENCRYPTION_KEY` is only in core-iam and `VNC_PASSWORD_ENCRYPTION_KEY` only in webvnc-proxy. AES-GCM has no AAD (L-level). |
| Error taxonomy | Pass. `mapError` defaults to 500 and the Huma 5xx scrubber is tested. ~~CLAUDE.md is stale here: it still says unknown errors become a 422 carrying the raw text.~~ Fixed in CLAUDE.md 2026-12-10. |
| Locking on allocation and quota | Pass in core-iam (ports, peer IPs, sub-site limit). **Fail** in webview quotas: count-then-insert with no lock (`service.go:236,425`). |

---

## 3. Findings (ranked)

### 3.1 High

| # | Where | Issue | Fix |
|---|---|---|---|
| H1 | `core-iam/internal/httpapi/internal.go:65`, `service.go:2618`; `deploy/docker-compose.node.yml:86` | **The internal plane trusts one flat token.** Every remote node holds `INTERNAL_API_TOKEN`. With it, a node can fetch **any** site's decrypted runner conf (WG private key) and runner-auth. It can also heartbeat under another node's name and overwrite that node's `api_url` (`vpn.go:128-216`), after which core-iam pushes PSKs and VPN payloads to the attacker's URL. | **Won't fix (decision 2026-12-09): one shared global internal token for all nodes is kept.** Give each node a token bound to `name`. Scope `runner-conf` / `runner-auth` to `/internal/nodes/{name}/...` and check `site.tunnel_node_id`. Refuse an `api_url` change without that node credential. |
| H2 | `webview-engine/internal/httpapi/internal.go:107` | `_ = json.Decode(&body)` before `HandlePortalEndpointsChanged`. An empty or malformed body means `AllowedEndpoints=nil`, which **unlinks every device on the portal** and cascades to mappings and widgets. The same pattern is in `webvnc-proxy/internal/httpapi/internal.go:97`, where it drains the portal's VNC targets. | **Fixed in both services, with tests.** Return 400 on a decode error. Distinguish a missing field from an empty list. |
| H3 | `runner-orchestrator/.../orchestrator.go:224` (lock only taken at `:851`) | **`EnsureRunner` / `DeleteRunner` / `RestartRunner` take no per-site lock.** Push, restart and the reconcile heal can interleave Stop/Remove/Create on the same container name. Two `isNew` callers can each mint a token, leaving the container's token different from the DB's (Unauthenticated until recreated). | **Fixed (per-site `siteLocks` + snapshot check).** Wrap all three in `lockSiteConfig`, as `vpn.go` already does. |
| H4 | `orchestrator.go:485` vs `:583-603`; `vpn.go:635` vs `:695-707` | **Orphan GC uses a stale snapshot.** Desired state is fetched before a loop that can run for minutes (up to 20 s per `ensureConfigured`). A site pushed during the loop is treated as an orphan and its container removed. On the runner path this also deletes its DB row and drains it. | **Fixed (per-site `siteLocks` + snapshot check).** Re-read desired state just before GC, or skip rows created after the snapshot. Re-check under the site lock. |
| H5 | `webview-engine/internal/engine/portals.go:1240` | The **portal write allowlist is not enforced.** `WritePortalRegister` checks the member policy and link only. `portal_register_writes`, `portal_history_grants` and `portal_alarm_grants` are written by the API and returned in config, but nothing reads them. | **Fixed by removal (decision 2026-12-09): grant tables dropped in webview migration 00004, routes and `WriteMode` capability removed.** Enforce them, or delete the routes and tables. An advertised allowlist that does nothing is worse than none. |
| H6 | `core-iam/internal/service/service.go:546` | **Refresh rotation race.** The rotate `UPDATE` has no `revoked_at IS NULL` guard and RowsAffected is not checked, so two concurrent refreshes with the same token both succeed and fork the chain, bypassing reuse detection. The revoke-all at `:515` is `_, _ =`. | **Fixed: guarded rotate + RowsAffected check; a concurrent duplicate is treated as reuse. Verified against Postgres 18.** `WHERE id=? AND revoked_at IS NULL`; require RowsAffected == 1. Log the revoke-all error. |
| H7 | `webvnc-proxy/internal/proxy/bridge.go:1005-1008` | **The VNC idle timeout never fires on a live screen.** Every browser byte counts as activity, and noVNC sends a FramebufferUpdateRequest after each update. The comment claims otherwise. | **Fixed: `rfb.InputActivityWriter` resets idle only on input messages; falls back to counting all traffic if framing is lost.** Classify messages with `rfb.parseClientMessage` and count only Key/Pointer/CutText. |
| H8 | `runner-orchestrator/internal/backend/docker.go:86`; `vpnbackend/docker.go` (same pattern) | `io.Copy(io.Discard, pull)` ignores `errorDetail` messages inside the pull stream, so a failed pull returns nil. `Ensure` then removes the running container and `Create` fails, taking the site down. This defeats "pull before teardown". *Plausible as a real outage; the swallowed error is confirmed.* | **Fixed: pull stream decoded with `jsonmessage`; test in `backend/docker_test.go`.** Decode the stream (`jsonmessage.DisplayJSONMessagesStream`), or `ImageInspect` after the pull. |
| H9 | `webview-engine/internal/engine/hub.go:382-413` -> `portals.go:1386` | **Alarm fan-out runs on the poll goroutine.** Each alarm transition runs `ProjectAlarmForPortalWS` per portal WS client, at about 8 queries each, sequentially, with a 2 s timeout each, inside `pollDevice`. With many portal tabs open, device polling stalls. | **Fixed: portal projection runs on a FIFO worker off the poll path, once per portal scope per event; test in `hub_alarm_fanout_test.go`.** Compute the allowed rule set once per (portal, event), or cache it with invalidation on link change. Move the fan-out off the poll path. |

### 3.2 Medium

| # | Where | Issue | Fix |
|---|---|---|---|
| M1 | `runner-orchestrator/.../vpn.go:596-603` | `SyncVPNFromMainOnce` fetches outside the lock and saves inside, so it can overwrite a newer pushed snapshot and re-add a removed peer. | **Fixed (per-site `siteLocks` + snapshot check).** Fetch under the lock, or compare a revision. |
| M2 | `backend/docker.go:126-130,218-224`; `orchestrator.go:342-350` | `_ =` Stop/Remove, then Create. A failure leaves no container. A DB failure after create loses the minted token. | **Partly fixed: Remove errors now checked, old container restarted on failure, token-decrypt rotation logged. Not done: persisting the token before `Ensure`, because a DB failure after create already self-heals with one recreate on the next reconcile.** Check errors (ignore NotFound). Persist the token before `Ensure`. |
| M3 | `alarm/engine.go:674-690,878,938` | `evaluateRuleSample` reads state, unlocks, does I/O, then writes back unconditionally. This can re-latch an alarm for a rule that was deactivated, or a site that was dropped or frozen, in the meantime. | **Fixed: write-backs re-check the rule and a per-site generation under the lock; a raced insert is cleared; rules reload every 60s.** Check a per-rule generation number before the write-back. Add a periodic `ReloadRules`. |
| M4 | `engine/service.go:177-191` | `reloadAsync` discards reload errors, and the alarm engine never retries. After one DB blip, an edited rule is polled but never evaluated. | **Fixed: errors logged, mutation reloads coalesced (one running + one queued), both reloads serialized.** Log the error. Coalesce reloads through one goroutine with a dirty flag. Reload periodically. |
| M5 | `pkg/valkey/keys.go:197,207`; `core-iam/service.go:2243-2305` | core-iam reads webview and VNC runtime keys (samples, WS sessions with emails, VNC sessions) directly from Valkey. That bypasses `:8081` and is why per-service payload types live in `pkg/`. | Add a `/internal/sites/{id}/diagnostics` endpoint on each service and move the types back into their owning service. |
| M6 | `engine/service.go:406,489` | Device host containment is skipped when the subnet list is empty, so a device can be created at any IP. | **Fixed in webview-engine and webvnc-proxy: an empty subnet list now rejects every host (unless `DEV_DIRECT_DIAL`).** Fail closed unless `DEV_DIRECT_DIAL`. |
| M7 | `webview-engine/internal/httpapi/public.go:2328,258` | REST middleware and CSV export ignore `authz.IsActive` (WS checks it). Members can still write, read history and ack alarms on deactivated sites. | **Partly fixed: register writes on an inactive site now return 409 up front. Viewing config and history stays allowed, which matches the UI banner ("connectivity paused").** Check `IsActive` in `humaSiteAuthzMiddleware` and the CSV handler. |
| M8 | `pkg/auth/jwt.go:187-255` | JWKS is never refreshed for a known kid, so key rotation under the same kid breaks verification until restart. Misses on unknown kids are not singleflighted (stampede with JWKS down). An empty JWKS response wipes the cache. The body has no size limit. | **Fixed: one fetch at a time, rate limit set before fetching, one refetch on bad signature, empty set keeps old keys, 1 MiB body cap.** Singleflight. Refetch once on failure for a known kid. Keep the old keys on an empty set. `LimitReader`. |
| M9 | `core-iam/service.go:1186,1236` | No guard against demoting, disabling or deleting the **last** platform admin. | **Fixed: `ensureAnotherActiveAdmin` locks active admin rows in the tx; checked under concurrency against Postgres.** In a tx, count the other active admins under `FOR UPDATE`. |
| M10 | `core-iam/service.go:1696-1719` | `SetSiteActive` commits, then a push failure returns 500 **and skips cache invalidation**. | **Fixed: cache invalidated right after commit; a failed runner push is a `warnings` entry, shown as a toast.** Invalidate right after commit and return the push failure as a `warning`. |
| M11 | `core-iam/service.go:740-774` | Forgot-password sends mail synchronously only for existing users, which is a timing oracle that contradicts the anti-enumeration comment. | **Fixed: lookup, token and mail run on a detached goroutine (max 8 at once, extra requests dropped and logged).** Do the work on a detached goroutine. |
| M12 | `core-iam/vpn.go:569` then `:590` | Two node rows are locked in request order. Concurrent creates with swapped nodes can deadlock (40P01 becomes a 500). *Plausible.* | **Fixed: site create locks all node rows in id order first (serializes site creates).** Lock both rows in one query `ORDER BY id`. |
| M13 | `core-iam/vpn.go:1438-1461,1636` | If the payload build fails, the push is skipped silently (no warning, no log). `DeleteVPNPeer` (`:1974`) handles this correctly. | **Fixed: all four call sites log and return a warning.** Mirror the `:1974` pattern. |
| M14 | `core-iam/service.go:1270,1324,2605`; `portals.go:773` | N+1 queries: portal endpoints per portal, and token policies per site on **every node poll**. | **Fixed for the hot paths: node poll and site list load portals and endpoints in 2 queries total (old and new output identical on seeded Postgres). Per-portal admin pushes left as is.** Batch with `IN (...)`. |
| M15 | `core-iam/service.go:1721-1760` | `DeleteSite` deletes the remote VPN server before the DB row, and runs up to 4 sequential 10-20 s calls on the request ctx. | **Fixed: DB row deleted first; the 4 remote calls run after the response, in parallel, on a detached 2 min context. webview-engine and webvnc-proxy both sweep orphaned site data hourly through the shared `pkg/sitesweep` (a site must be unknown on two consecutive runs, so brand-new sites are safe).** DB delete first, then cleanup on a detached ctx (reconcile covers leftovers). |
| M16 | `hub.go:302,336-350`; `history/ingester.go:116` | `latest` is never pruned. Slow WS clients silently lose frames, alarm frames included (the comment says "drop oldest"; the code drops the newest). Ingester overflow does an O(n) `copy` under the mutex. | **Fixed: a client with a full buffer is closed with 1013 and reconnects with a snapshot; site drain drops its `latest` entries; ingester overflow drops the oldest 10% at once.** Prune on delete or drain. Disconnect a client after N drops. Use a ring buffer. |
| M17 | `history/store.go:378-452`; `service.go:1877` | `GetTSDBUsage` runs a full `COUNT(*) GROUP BY` over the raw table and both aggregates, uncached without Valkey. Pruning does 4 statements per history entry with no deadline. | `approximate_row_count`, singleflight and a cache. Batch pruning and give it a timeout. |
| M18 | webview migrations `00001-00003` | FK columns used by cascades have no index: `alarm_events.rule_id` (only a partial index), `register_mapping_id` in several tables, `portal_*` link tables. | **Fixed: 8 indexes in `00004_drop_grants_policies_add_fk_indexes.sql`; up/down/up checked on Postgres, cascade lookup now an index scan.** New migration adding the indexes. |
| M19 | `alarm_events`, `vnc_sessions` | No time-based retention. | **Fixed: CLEARED alarm events and ended VNC sessions older than 365 d purged hourly (ACTIVE / open rows never).** Purge after, for example, 365 d in the existing hourly maintenance loop. |
| M20 | `db/tsdb/sql/003_continuous_aggregates.sql` | `data_value_1m` is kept for 1 y but only read for ranges of 7 d or less, roughly 60x the storage of the 1h rollup with no reads. | **Fixed differently: 1m stays at 1 y, because a history entry's `retention_days` (up to 365) is now honored for both rollups. Pruning runs weekly, one batched DELETE per table per retention value, with 7 d slack (checked on compressed TimescaleDB chunks). Old 6h-or-shorter windows read 1m since raw is gone after 30 d.** New migration: 1m retention of about 30 d. |
| M21 | `webvnc-proxy/bridge.go:894,1155` | Dial errors shown to Site Members include `site-runner-...:9000` / `TunnelStream`. This breaks the UI rule against naming internal services. | **Fixed: raw error is logged only; message keeps the target host:port.** Send a generic message and log the details. |
| M22 | `pkg/wirerelay/client.go:25` | gRPC to runners uses insecure transport with the admin token. With `TUNNEL_PUBLISH_PORTS`, the token crosses hosts in cleartext. *Plausible exposure, depends on deployment.* | mTLS, or document a private-network requirement. |
| M23 | `core-iam/main.go:94`; `runner-orchestrator/main.go:139,161` | Wrong-in-prod defaults are accepted silently (`PUBLIC_BASE_URL=localhost:5173`, `NODE_PUBLIC_HOST=localhost`, empty `MAIN_SERVER_URL`). | `mustEnv`, or fail on localhost when `COOKIE_SECURE=true`. |

### 3.3 Low (grouped)

- **Silent errors (158 `_ =` sites; most are fine, these are not):**
  - Valkey invalidation in core-iam (`service.go:335-368`).
  - Heartbeat `UPDATE` (`vpn.go:214`), after which the liveness key is still written.
  - Token revoke on disable (`service.go:1224`).
  - `DeleteSite` lookup (`:1721`).
  - Orchestrator DB writes on `context.Background()` with no timeout (`vpn.go:401-534`).
- **Fail-open revalidation** in the WS hub (`hub.go:578`) and VNC (`bridge.go:660`, up to 8 h without revocation). Disconnect after K consecutive failures.
- **Quota TOCTOU** in webview (`service.go:236,425`). Alarm rules ignore site `Limits` and use the constant 200 (`alarms.go:298`).
- **Maps that only grow:** sitecache, ingester, alarm email maps, provider `devices`, and the orchestrator lock maps.
- **Shutdown:**
  - webvnc runs `DrainAll` before `Shutdown`, so new sessions are still accepted after the drain.
  - The orchestrator waits 10 s but handlers can run for 45 s, and its loops are not awaited.
  - Three public servers set no `IdleTimeout`.
- **Valkey policy differs by service:** three services exit at boot and fail readyz when Valkey is down; webview continues degraded. Pick one policy.
- **`DelByPrefix`** does a full SCAN under one 2 s budget (`pkg/valkey/client.go:171`).
- **`parseDuration`** skips non-digits, so `"1.5d"` parses as 15 days, and it contains an `os.Stdout.Write(nil)` no-op (`core-iam/main.go:226`). The orchestrator's copy has no `d` support.
- **Dead schema:** `site_portals.expires_at` and `site_portal_members.expires_at` are never enforced.
- **Unbounded admin lists** (users, sites, portals, runners, nodes). Fine for now; add pagination when the fleet grows.
- **The "hide operator identity" rule exists in 4 copies** with different behaviour (webview `service.go:118,1205,1240`, `portals.go:1359`).
- **Schema says `format:"ipv4"`** but VNC targets accept IPv6 (`webvnc public.go:257`).
- **RFB 3.3 targets in view-only mode** misframe because no security-choice byte is sent (`rfb/filter.go:134`). It fails closed. *Plausible.*
- **DB role passwords** are set only on first migrate (`db/oltp/sql/002_roles.sql`).
- **`pkg/auth/middleware.go:102`** builds JSON by string concatenation with a hand-written itoa.

---

## 4. Dependencies and coupling (checklist 2)

| Check | Result |
|---|---|
| `pkg/` imports `services/` | None |
| Cross-service `internal/` imports | None |
| `go mod tidy` drift | None on 2026-12-09. One indirect module since `b86b210` (F10 in section 8). |
| Duplicate routers or drivers | None in practice. chi is only the Huma adapter and internal router. pgx, `database/sql` and bun share one pool. |
| Heavy trees | `docker/docker` (+30 otel packages) is linked **only** into runner-orchestrator. The other binaries have 366-455 deps and no Docker. |
| God package | `pkg/internalclient/types.go` (500 lines): wire DTOs, site-limit business bounds (`SiteLimits.Validate`, cyclo 28) and an import of `pkg/valkey` for wire types. Split it into contracts and client and stop importing valkey. `pkg/valkey/keys.go` holds other services' payload structs (see M5). |
| Fan-in | `core-iam IAMService`: 8 concrete collaborators, 4 files of 1.2k-2.6k lines. Split along existing seams (auth, sites/portals, VPN, nodes/runners) when the next feature lands there. |
| Version pinning | Dockerfiles and compose pin versions. **CI actions use major tags** (`actions/checkout@v7` etc.), not SHAs. `nginx:1.27-alpine` / `node:24-alpine` are minor/major tags. |
| CVEs | govulncheck: 0 reachable. 5 exist in required modules but are not called. |

---

## 5. Complexity hot spots (checklist 3)

Average cyclomatic complexity is **7.45**, which is healthy. The outliers are concentrated:

| Function | Lines | Cyclo | Cognit | Note |
|---|---|---|---|---|
| webview `httpapi.NewPublicRouter` (`public.go:208`) | 2,080 | 209 | 468 | Split into `registerDevices/Dashboards/History/Alarms/Portals(api, svc)`. Mechanical, no behaviour change. |
| core-iam `httpapi.NewPublicRouter` (`public.go:198`) | 1,690 | 80 | 158 | Same split. |
| orchestrator `httpapi.NewRouter` (`router.go:113`) | 401 | 69 | 198 | Same split. |
| core-iam `CreateVPNPeer` (`vpn.go:1149`) | 327 | 75 | 177 | Split validate / allocate-in-tx / render / push. |
| core-iam `createManagedSite` (`vpn.go:480`) | 298 | 53 | 100 | Same phases. |
| `wireguard.ParseAndNormalize` (`conf.go:81`) | 288 | 84 | 136 | Well tested (73%). Leave it. |
| webvnc `HandleStream` (`bridge.go:791`) | 280 | 40 | 77 | Extract handshake and pump setup. |
| `main()` x4 | 157-311 | 24-58 | - | Copy-pasted env helpers (`getEnv`, `mustEnv`, `parseBool`, `parseIntEnv`, dual-server start/stop) with diverging semantics. **Fixed (env part): `pkg/env` (`Get`, `Must`, `Bool`, `Int`, `Duration` with `d` suffix) and `telemetry.ReadyzURL` replace the copies; `sitecache` moved to `pkg/sitecache` for both consumers. Dual-server start/stop still duplicated.** One ~30-line `pkg/env`, no framework. |

God files (over 1,500 lines): core-iam `service.go` (2,648), `vpn.go` (2,449), `public.go` (2,013); webview `public.go` (2,401), `service.go` (1,907), `portals.go` (1,734).

Duplication worth removing:

- `backend/docker.go` vs `vpnbackend/docker.go` (~70% the same).
- `orchestrator.go` vs `vpn.go`: lock maps, token minting, health fan-out.
- The webview+webvnc fan-out loop in core-iam, copy-pasted 6 times.
- The "site or portal?" resolution in core-iam, repeated about 7 times.

**Concurrency inventory:** 38 goroutine spawn sites. Lock discipline is mostly good: no lock is held across network I/O except the intentional per-device Modbus mutex, and no lock-order cycles were found. The problems are reconcile ordering (H3, H4, M1) and check-then-act state in the alarm engine (M3).

---

## 6. Automated validation results (checklist 5)

| # | Check | Result |
|---|---|---|
| 1 | `go build ./...`, `go vet ./...` | Pass |
| 2 | `go test -race -count=1 ./pkg/... ./services/...` | Pass. **Total coverage 17.5%.** |
| 3 | Lowest coverage (logic packages) | orchestrator 3.1%, core-iam service 6.0%, webview engine 10.2%, webview history 18%, webview httpapi 18%. 0%: `pkg/db`, `pkg/valkey`, `pkg/k8s`, `pkg/vpnagent`, orchestrator backends, webvnc sitecache. Best: password 81%, crypto 76%, wireguard 73%, wirerelay 73%. |
| 4 | staticcheck | Clean |
| 5 | gocyclo over 15 / gocognit over 20 | 40+ functions each; top list in section 5 |
| 6 | deadcode | 11 unreachable funcs: `auth.NewSignerFromKey`, `auth.RequireAuth`, `auth.RequirePlatformAdmin`, `internalclient.DefaultPortalCapabilities`, `password.Verify`, `alarm.Engine.SetEmailRateLimits`, `TelemetryHub.IssueTicket`, `history.NewIngester`, `Ingester.DroppedRows`, `provider.coalesceModbusReads`, webvnc `Cache.GetRuntimeState`. Some are test-only helpers; delete the rest. |
| 7 | govulncheck | 0 reachable vulns |
| 8 | gosec (medium or higher) | Mostly noise: G115 int conversions in Modbus/RFB framing (bounded by protocol), G405/G502 `crypto/des` (required by VNC auth), G124 cookie (Secure is driven by `COOKIE_SECURE` and is fine). G118 is worth reading: goroutines on `context.Background()` at `bridge.go:349,390`, `service.go:1144`, `alarm/engine.go:473`. |
| 9 | Import graph | Clean (section 4) |
| 10 | Duplicate-key detection | `strings.Contains(err.Error(), "duplicate key")` at **19 sites** (core-iam 6, webview 11, webvnc 2). Replace with one helper, `errors.As(err, &pgconn.PgError{}) && Code == "23505"`, in `pkg/db`. |
| 11 | `docker compose config` (local, prod, staging, node) | All valid |
| 12 | Not run | golangci-lint, OpenAPI diff, benchmarks and pprof. No benchmarks exist. goose Up/Down on a disposable DB was run on 2026-12-10 (section 8.2). |

---

## 7. Recommended order of work

1. **Security, small diffs:** H1 (per-node token + scope `runner-conf`/`runner-auth`), H6 (refresh guard), H2 (400 on bad body, 2 files), M7 (`IsActive` in REST), M21 (generic dial error).
2. **Orchestrator correctness:** H3 (per-site lock around Ensure/Delete/Restart), H4 (fresh desired state before GC), H8 (pull-stream error), M1, M2. Add tests here first; at 3% coverage this is the riskiest package.
3. **Decide on the portal grants:** enforce them or drop them (H5).
4. **Hot-path perf:** H9 (alarm fan-out off the poll goroutine), M16, M17.
5. **Cheap hygiene:**
   - `pkg/db.IsUniqueViolation` (19 call sites).
   - ~~`pkg/env` for the four `main.go` files.~~ Done.
   - Split the three router builders into per-resource `register*` functions.
   - Delete the dead code.
   - ~~Fix the stale `mapError` line in CLAUDE.md.~~ Done.
6. **Schema follow-ups:** one migration with the missing FK indexes, 1m aggregate retention and alarm/VNC session retention (M18-M20).

### Deliberately not recommended

- Interfaces across all of core-iam just for tests. Add them only where tests are being written (orchestrator backends already have them).
- A bootstrap framework for `main.go`. A 30-line `pkg/env` is enough.
- Pagination or a generic list layer now. Wait for fleet size to require it.
- Growing `pkg/k8s` before K8s exists.

---

## 8. Follow-up review of the fix branch (2026-12-10)

Scope: `main..HEAD` on `fix/bugfix&security-imp` (11 commits, `8732b85`..`38be6c3`, 66 files, +2538/-1351), the branch that implements the fixes above. Frontend files touched by the branch are included. Method: an independent reviewer read the diff without the author's notes, plus a separate commit-by-commit pass. F1 and F2 were reproduced; the rest are read from the code.

### 8.1 Findings

| # | Where | Issue | Fix |
|---|---|---|---|
| F1 | `pkg/auth/jwt.go:246` | **JWKS fetch queues requests when core-iam hangs.** `refetch` stamps `lastAttempt` before the fetch, and the HTTP client timeout (5 s) equals `jwksMinRefetchInterval` (5 s). When the first fetch times out the rate-limit window has already expired, so every waiter behind `refreshMu` runs its own 5 s fetch in turn. Reproduced: 3 concurrent requests returned after 5, 10 and 15 s with 3 fetches; before `f63da77` they failed in parallel after 5 s. A fetch aborted by one caller's cancelled request also blocks retries for 5 s. Only matters while a consumer has no cached key for the token (fresh start or new kid) and core-iam accepts connections without answering. | Stamp `lastAttempt` when the fetch finishes, or make the window longer than the client timeout. Fetch with a context detached from the caller. |
| F2 | `webview-engine/internal/engine/service.go` (sweep query) | **The hourly orphan sweep deleted sub-site write permissions.** Sub-site member policies were stored in `member_policies` with `site_id` set to the portal ID, but the sweep's known-site set holds physical site IDs only, so the portal was taken for a deleted site and `DeleteSiteData(portalID)` removed its policies. Present on `main` too (there on the first hourly run; on this branch on the second). Reproduced on a disposable Postgres: write allowed before, denied after the second sweep. | **Fixed by removal (decision 2026-12-10): member policies are gone. Every Site Member of a site or sub-site may write writable registers; the role alone decides. Table dropped in webview migration `00004`, the three `/operator/member-policies` routes, the `canWrite` response fields and the "Member Policies" tab removed.** |
| F3 | `core-iam/internal/service/service.go:575` | **A concurrent duplicate refresh logs the user out everywhere on plain HTTP.** Since `643e1f7` the loser of a rotation race revokes the user's whole refresh chain. The SPA prevents the race across tabs with Web Locks (`stores/auth.ts:107`), which browsers expose only in secure contexts (HTTPS or localhost). On a plain-HTTP deployment reached by IP or hostname the fallback is unserialized, so two tabs refreshing together revoke every session of that user. | Accept as the price of reuse detection and document that production must be HTTPS, or treat a duplicate within a few seconds of the rotation as a benign retry (return 401 without revoking the chain). |
| F4 | `runner-orchestrator/.../sitelock.go:57` | `unlock` stamps `releasedAt` for every holder, so `touchedSince` is true after the health fast path's own reconfigure and after pushes that failed, not only after a push that changed desired state. A reconcile, pull or GC that had to wait for the lock always skips that site for the cycle. Healing is delayed by one or more cycles; nothing is applied wrongly. | Stamp only on paths that changed desired state (a `markChanged()` called by the push handlers), not in `unlock`. |
| F5 | `webview-engine/internal/engine/service.go:52` | A register write on an inactive site shows "entry already exists on this site: site is inactive, device writes are paused". `ErrSiteInactive` wraps `ErrConflict` and inherits its text, and `mapError` returns `err.Error()` as the 409 detail. | Make `ErrSiteInactive` its own sentinel and map it to 409 explicitly. |
| F6 | `webview-engine/internal/engine/service.go:1565` | A failed weekly history prune is not retried for seven days: `lastHistoryPrune` is set before the deletes run and is not reset when `PruneMappingsBefore` fails. | Set it only after every group succeeded, or clear it on error so the next hourly tick retries. |
| F7 | `webview-engine/internal/engine/hub.go:409` | Sub-site clients can miss an alarm raise or clear: when `portalAlarmQ` (256 jobs) is full the job is dropped with a log line only, while `wsClient.send` closes slow clients precisely so alarm frames are never missed silently. | On a full queue close the affected portal clients with 1013 (`c.slow()`) so they reconnect and reload state. |
| F8 | `frontend/src/modules/operator/VncSessionView.vue:360` | The VNC idle dialog labels any disconnect as "inactivity" while it is open (for example a site deactivation during the countdown). `checkIdle` can also show the dialog after the session already ended, because it does not re-check the connection after its `await`. | Take the idle reason from the server close reason, and re-check `rfb`/`status` after the await. |
| F9 | `core-iam/internal/service/portals.go:790` | `syncAffectedPortals` returns with no log and no warning when `portalCIDRsByID` fails, so the runner token push is skipped silently. The node still converges on its next pull. | Log the error and return a warning like the other skipped pushes. |
| F10 | `go.mod` | `go mod tidy` is not clean since `b86b210` imported `docker/docker/pkg/jsonmessage`: it wants `github.com/Azure/go-ansiterm` (indirect, Windows-only) added. Linux builds, Docker builds and CI are unaffected. | Run `go mod tidy` and commit `go.mod`/`go.sum`. |
| F11 | webview migration `00004` | **Rollback needs the Down migration.** The previous image still reads the three portal grant tables (portal config and portal delete) and `member_policies` (every Site Member workspace load and write). Rolling back the image alone breaks those paths. The Down block was tested and restores the tables empty. | Operational note, no code change: before starting an older webview-engine image, apply the Down block of `00004` (goose down to version 3, or run its SQL by hand). |
| F12 | `core-iam/internal/service/service.go:774` | Password-reset requests beyond 8 in flight are dropped with a log line and the caller still gets 202. Traefik limits auth routes to 15/min per source IP, so filling the slots needs many sources. | Acceptable. If it ever shows in logs, queue instead of dropping. |
| F13 | `docs/ARCHITECTURE.md` D14, `CLAUDE.md`; `pkg/telemetry/telemetry.go:134`, `webvnc-proxy/.../bridge.go:1175` | Stale docs (D14 said the VNC idle timeout is 15m; CLAUDE.md said `internal/sitecache` and described `mapError` as returning 422 for unknown errors) and two doc comments sitting on the wrong function (`ReadyzURL`, `IdleTimeout`). | **Fixed 2026-12-10.** |

### 8.2 Validation run on 2026-12-10

| Check | Result |
|---|---|
| `go build ./...`, `go vet ./...`, `gofmt -l` | Clean |
| `go test -race -count=1 ./pkg/... ./services/...` | Pass |
| Frontend `pnpm type-check`, `pnpm i18n:check` | Pass (`en` and `hu` in parity) |
| goose Up on a disposable Postgres 18, all four services | Pass (core-iam 3, orchestrator 2, webview 4, webvnc 3) |
| goose Down/Up of webview `00004` | Pass: tables and indexes restored on Down and removed/recreated on Up |
| Squash of the branch's three webview migrations into `00004` | `pg_dump --schema-only` of the old six-file chain and the squashed four-file chain is identical after Up, after Down to 3, and after Up again |
| govulncheck | 0 reachable. 5 advisories in required modules, not called |
| `go mod verify` | Pass |
| `go mod tidy -diff` | Drift (F10) |
| Env var names read by the services, `main` vs branch | Same 67 names, so no compose or `.env` example drift |

Not run: anything against a live stack, frontend dependency audit (the branch does not change frontend dependencies).

### 8.3 Suggested order

1. F1 before release: it is the only regression that can stall every request.
2. F3: decide (HTTPS-only note or a grace window).
3. F5, F6, F7, F9, F10: small independent diffs.
4. F4 and F8 when the orchestrator or the VNC view is next touched.
