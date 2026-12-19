# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- **System integrators & maintenance engineers** managing multiple remote customer sites across industrial, HVAC, energy, and building-automation deployments. They configure remote connectivity, devices, dashboards, alarms, VNC endpoints, and delegated customer access across sites.
- **End-customer plant / facility operators** monitoring their assigned sites daily, inspecting live Modbus telemetry and historical trends, operating permitted remote HMIs via browser VNC, and acknowledging alarms.
- **Platform administrators** (internal operational role) provisioning sites, managed or external WireGuard tunnels, orchestrator nodes, service feature flags, and global accounts.

## Product Purpose

WireDeck is a centralized, multi-site industrial site control plane that gives integrators and facility operators secure browser-based visibility, telemetry, alarming, and remote HMI access across distributed sites without requiring local VPN clients for day-to-day operations.

Success means an operator can immediately see which sites are online, notice and triage unacknowledged alarms accurately (by severity), inspect live or historical register values, and open remote VNC sessions reliably, while an integrator can onboard, configure, and safely delegate sites and sub-sites from one control plane.

## Positioning

- **Browser-first industrial remote operations:** Live Modbus dashboards (WebView), time-series history, multi-channel alarm workflows, and remote HMI access (WebVNC) run in the browser over isolated per-site WireGuard tunnels, with no local VPN client required for operators.
- **Turnkey multi-site and sub-site delegation:** Integrators can grant scoped customer access to sites and sub-sites without exposing VPN configuration, network plumbing, or platform-level administration.
- **Unified managed VPN & endpoint provisioning:** Combines managed per-site WireGuard servers and automated MikroTik RouterOS (`.rsc`) provisioning alongside generic WireGuard (`.conf`) endpoints and externally hosted WireGuard tunnels in one platform.

## Operating Context

- Three strictly separated web surfaces served by one modular SPA:
  - **Site Services / Operator shell** (`/`): site overview, live Modbus WebView dashboards, browser WebVNC sessions (including full-viewport session tabs), historical register charts, and global/per-site Alarm Center.
  - **Site Operator workspace** (`/sites/:siteId/manage/*`): site settings (site rename and tunnel status), non-system VPN endpoints (live status, rename/notes, `.conf`/`.rsc` config download), site member invitations (`SITE_MEMBER`), full sub-site management (create, edit, services within parent flags, endpoint attachment, activate/deactivate, delete), VNC targets, WebView devices/registers/dashboards/history/alarm rules (including custom alarm email templates with Europe IANA timezones), and site metrics.
  - **Platform Admin console** (`/admin/*`): site lifecycle, per-site service enablement, WireGuard/managed VPN servers and peer provisioning, orchestrator nodes, runners, and global user administration.
- Used across desktop browsers and mobile viewports (including mobile alarm triage and site checks).
- Supports both dark and light themes via user preference.

## Capabilities and Constraints

- **Strict 3-role separation (`Platform Admin`, `Site Operator`, `Site Member`):**
  - Site Members can read enabled site services, write explicitly writable registers, and acknowledge alarms; access boundaries are enforced per resource (register access mode, VNC target access mode), not per-member policy matrices.
  - Site Operators manage site-level resources, rename sites, create/edit/delete sub-sites (within parent site limits and service flags), rename/annotate and download configs for non-system VPN endpoints, and invite `SITE_MEMBER` users; they never see hidden system VPN peers, WireGuard server secrets, physical site feature flag toggles, or Platform Admin controls.
  - Copy visible to Site Members or Site Operators must never mention Platform Admins, the Platform Admin console, or internal infrastructure names (`MailGopher`, `Valkey`, `WireRelay`, `WireGate`).
- **Bilingual localization (`en` and `hu`):**
  - All user-facing text lives in `frontend/src/locales/<lang>/<namespace>.json` and must maintain 1:1 key and placeholder parity (`pnpm --dir frontend run i18n:check`).
  - Hungarian uses idiomatic phrasing, polite `Ön` register, and `Adatpanel` / `adatpanel` (never `Műszerfal`).
  - Technical and industrial terms are never translated (`WireDeck`, `WireGuard`, `Modbus`, `WebVNC`, `WebView`, `Runner`, `RouterOS`, `MikroTik`, `CIDR`, `MTU`, `SITE_MEMBER`, `SITE_OPERATOR`).
- **Copy punctuation rule:** Use ASCII `-` and `_` only in UI copy; never use em-dashes, en-dashes, or other Unicode line characters.
- **Operational UI constraints:**
  - Use the project's custom select control (`CustomSelect.vue`), never native `<select>` elements.
  - Platform Admin per-site service controls use a dynamic list-based view rather than hardcoded checkboxes.
  - Main views use full horizontal width (`w-full`) and hide manual Refresh buttons on mobile viewports.
  - Alarm badge semantics: navigation counters reflect **unacknowledged active** alarms only; site card summaries reflect **all active** alarms; both use consistent 3-tier severity mapping (critical, warning, info).
- **Schema-strict backend contracts:** Public HTTP APIs use Huma v2 strict JSON Schemas (`additionalProperties: false`); frontend DTO types in `frontend/src/types/*.ts` must stay aligned with Go structs.

## Brand Commitments

- **Name & tagline:** `WireDeck` — `Industrial Site Control Plane`.
- **Logo / mark asset:** `frontend/public/favicon.svg`.
- **Voice:** Direct, technical, operational, and calm; respectful polite `Ön` tone in Hungarian; free of marketing hype or internal infrastructure jargon in operator-facing surfaces.

## Evidence on Hand

- Live runnable full-stack application (`frontend/` Vue 3 SPA + Go backend services via `deploy/docker-compose.local.yml`, local dev server via `pnpm --dir frontend run dev`).
- Legal document views wired at `/legal/privacy` and `/legal/terms` (backing legal sources under gitignored `docs/legal/`).
- Architecture and operational docs under `README.md`, `CLAUDE.md`, `deploy/PRODUCTION.md`, `docs/ARCHITECTURE.md`, and `docs/WIREGUARD-CONF.md`.
- **Absences not to fabricate:** No verified customer testimonials, third-party case studies, public customer counts, press quotes, or external benchmark claims exist in the repository; future work must not invent them.

## Product Principles

1. **Clarity under operational pressure:** Site connectivity, live register readings, and active/unacknowledged alarms must be scannable at a glance without forcing operators to decode clutter.
2. **Strict role and tenant boundaries in every surface:** What a role cannot control or should not know about (VPN plumbing, platform admin controls, internal services) stays completely absent from its interface and copy.
3. **Zero-friction browser access to industrial hardware:** Everyday monitoring, alarming, and HMI control work cleanly in a browser across desktop and mobile without local VPN client overhead.
4. **Honest system state:** Online, degraded, offline, stale, read-only, and acknowledged states are surfaced accurately from real runtime signals rather than masked behind optimistic UI.
5. **Bilingual industrial precision:** English and Hungarian are first-class peer experiences using authentic technical terminology and consistent domain vocabulary.

## Accessibility & Inclusion

- Target **WCAG AA** contrast in both dark and light themes across all three surfaces (including status badges, alarm severity states, and dense telemetry tables/charts).
- Ensure reliable **mobile and touch alarm triage** with comfortable touch targets and responsive layouts without horizontal overflow.
- Keep all forms, modals, custom selects, and navigation controls **fully keyboard-operable** with visible focus states.
