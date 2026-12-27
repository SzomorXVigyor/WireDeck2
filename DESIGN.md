# WireDeck2 UI Design Guide

This document defines the canonical UI design system and interaction conventions for WireDeck2 (`frontend/`). Treat it as the source of truth alongside `CLAUDE.md` for all new views, modals, tables, and refinements.

## 1. Design Mode & Philosophy

WireDeck2 is an **Operate-mode** industrial remote-access platform (WireGuard tunnels, Modbus dashboards, WebVNC, history, alarms). The interface exists to help Site Members, Site Operators, and Platform Admins perform accurate, high-stakes operational tasks without friction.

- **Scanability and predictability outrank decoration.** Every screen should feel calm, crisp, and immediately legible under control-room or field-laptop conditions.
- **No AI-slop scaffolding:**
  - Never stack cards inside modals or lists when flat hairline-divided rows belong there.
  - Never add decorative 4-card KPI hero strips when a quiet inline status strip communicates the result faster.
  - Never add eyebrows/kickers above headings, decorative gradient text, colored `border-left` stripes, or gratuitous entry animations.
  - Never invent intermediate concepts in user-facing summaries (for example, a renamed import item creates a **New** entry on the site - summarize the actual resulting site state: `New`, `Overwrite`, `Skip`).

## 2. Color & Surface System

WireDeck2 uses a dark-first neutral slate hierarchy with strict semantic color discipline:

| Role | Token / Class | Usage |
|---|---|---|
| Canvas / input wells | `bg-slate-950` | Page background, text inputs, sticky table headers (`bg-slate-950/95`), subtle alternating row surface (`even:bg-slate-950/45`) |
| Elevated surface | `bg-slate-900` | Modals (`BaseModal`), primary panels, alternating row surface (`odd:bg-slate-900/35`) |
| Structural border | `border-slate-800` | Modal header/footer dividers, outer panel edges |
| Interactive & row border | `border-slate-700/80` - `border-slate-700/90` | Input borders, secondary/Cancel button borders, high-contrast row dividers (`divide-y divide-slate-700/80`) |
| Primary text | `text-white` / `text-slate-100` | Headings, active tabs, row titles, input values |
| Secondary text | `text-slate-300` / `text-slate-400` | Column headers, metadata, secondary labels |
| Muted text | `text-slate-500` | Disabled/skipped states, hints, empty states |

### Semantic Accent Budget

Reserve color strictly for actions and real states:

- **Primary CTA & active state (`amber-500` / `amber-400`):** Primary button (`bg-amber-500 text-slate-950 font-semibold hover:bg-amber-400`), active tab underline, active selection tint (`bg-amber-500/[0.09]`), overwrite warning state.
- **Valid / New / Active (`emerald-400` / `emerald-500`):** Healthy status dots, new entries, active states, completed wizard step checks.
- **Error / Destructive / Blocked (`rose-400` / `rose-500`):** Validation errors, invalid subnets/endpoints, destructive actions, critical alarms.
- **Informational / Auto-dependency (`sky-400` / `sky-300`):** Auto-included cascade dependencies (`bg-sky-500/[0.07]`), informational indicators.

Keep row status indicators quiet: prefer a small `6px` semantic dot + crisp text (`inline-flex items-center gap-1.5 text-[11px]`) over loud bordered pill boxes on every row.

## 3. Typography & Numeric Data

- **UI sans font** for all headings, labels, navigation, buttons, and descriptions.
- **Monospace (`font-mono tabular-nums`) strictly for real technical data:** IP addresses, ports, CIDRs, Modbus addresses/registers, timestamps, and counters. Never use monospace as visual costume for prose.
- **Fixed, tight type scale:**
  - Page title: `text-lg font-semibold tracking-tight text-white sm:text-xl`
  - Modal / section title: `text-sm font-semibold text-white`
  - Primary body, controls, table rows: `text-xs`
  - Column headers, helper hints, validation errors: `text-[11px]`
- **Optical counter alignment:** Inline count + label strips must use `inline-flex items-center gap-2 leading-none` with identical font size (`text-xs`) on the counter and label so baselines and dots align cleanly.

## 4. Layout, Grids & Text-Length Resilience

- **Full-width page roots:** Always use `w-full space-y-5 sm:space-y-6` (never `mx-auto max-w-*`); standard container padding is `p-4 sm:p-5`.
- **Modal widths matched to task complexity (`BaseModal` `max-width`):**
  - `md`: Simple single-object create/edit forms (Device, Register, VNC Target).
  - `3xl`: 5-tab resource pickers (Sub-site Import, `.vconf` Export).
  - `4xl`: Multi-column configuration and resolution tables (`.vconf` Import wizard).
- **Fixed-track CSS Grid tables (text-length invariant):**
  - Never lay out multi-column interactive rows with `flex-wrap justify-between`, which breaks vertical alignment and wraps controls when names vary in length.
  - Use explicit CSS Grid templates with `minmax(0, 1fr)` for the primary name column and fixed pixel tracks for data and action columns (for example `grid-cols-[minmax(0,1fr)_168px_78px_212px]` for devices and `grid-cols-[minmax(0,1fr)_184px_212px]` for registers/dashboards/history/alarms, keeping an identical right action track across categories).
  - Apply `min-w-0` + `truncate` + `title` tooltips on every variable-length text cell.
  - Wrap dense tables inside `overflow-auto` with a minimum inner width (`min-w-[660px]` / `min-w-[540px]`) so narrow viewports scroll cleanly instead of crushing inputs.
  - Render inline validation errors on a dedicated full-width line below the grid row (`mt-1.5 text-[11px] text-rose-400`) so errors never distort column alignment.
- **Clear row separation:**
  - Use sticky column header bars (`sticky top-0 z-10 border-y border-slate-700/90 bg-slate-950/95`).
  - Separate entries with high-contrast dividers (`divide-y divide-slate-700/80`) plus subtle alternating row surfaces (`odd:bg-slate-900/35 even:bg-slate-950/45`).

## 5. Navigation, Tabs & Modal Footer Ergonomics

- **Tabs inside modals / pickers:** Use a clean underline tab bar (`h-10` tab items, `h-0.5 bg-amber-400` bottom indicator, tabular `selected/total` counter) instead of heavy pill buttons.
- **Multi-stage wizard stepper:** Keep it minimal and anchored directly beneath the modal header (`Select` -> `Configure` -> `Summary`), with 20px step markers (emerald check when completed, amber fill when active, slate border when upcoming).
- **Modal footer button placement:**
  - **Far left:** `Cancel` with a visible border (`border border-slate-700/90 bg-slate-900/60 text-slate-300 hover:border-slate-600 hover:bg-slate-800 hover:text-white`).
  - **Far right (grouped together):** Secondary step navigation (`Back` / `Change File`, bordered) directly adjacent to the primary action button (`Next` / `Summary` / `Import` / `Export`, `bg-amber-500 text-slate-950`).

## 6. Standard Form Controls & Shared Validation

Always reuse the shared input components and validators rather than raw HTML inputs:

- **Modals:** `components/BaseModal.vue` (focus trap, Escape handling, teleported backdrop).
- **Dropdowns:** `components/CustomSelect.vue` (never native `<select>`).
- **Site device / target IP fields:** `components/HostIpInput.vue` + `validateIpAddress` from `utils/validation.ts`.
  - Strips pasted CIDR suffixes automatically.
  - On `MANAGED` VPN sites, offers the teleported combobox of enabled `SITE` / `MANAGEMENT` VPN endpoints (`GET /api/v1/iam/sites/{id}/operator/vpn/peers`).
  - Device import on `MANAGED` VPN sites must only accept existing enabled VPN endpoint IPs (validated identically on frontend and backend via `wireguard.ContainsHost`); on `EXTERNAL` VPN sites, device IPs must fall inside the site's allowed LAN subnets.
- **Numeric / Port fields:** `components/NumericTextInput.vue` + `validatePort` / `validateIntegerRange` / `validateNumberRange` from `utils/validation.ts` (never raw `<input type="number">`, which suffers from accidental scroll-wheel increments and inconsistent decimal handling).
- **Post-async parent reloads:** Pass callback props (`onReload`, `onImported`, `onUpdated`) instead of relying on `emit(...)` after an `await`, because unmounting a tab or panel drops Vue events.

## 7. Localization, Copy & Role Separation

- **100% i18n coverage:** Never hardcode user-facing copy in `.vue` or `.ts` files. Keep `en` and `hu` namespaces in strict 1:1 parity (`pnpm --dir frontend run i18n:check`).
- **Typography hygiene:** ASCII `-` and `_` only (no em-dash or en-dash); never put raw `@` in `vue-i18n` JSON strings.
- **Hungarian conventions:** Idiomatic phrasing, polite `Ön` register, and `Adatpanel` / `adatpanel` (never `Műszerfal`). Keep technical terms untranslated (`WireDeck`, `WireGuard`, `Modbus`, `WebVNC`, `WebView`, `CIDR`, `RouterOS`, `MikroTik`).
- **Role boundary copy:** Never mention Platform Admins, the Platform Admin console, or internal infrastructure names (`Valkey`, `MailGopher`, `WireRelay`, `WireGate`) in copy visible to Site Operators or Site Members.
- **Mobile hygiene:** Touch targets at least `h-10` on mobile (`sm:h-9` on desktop); hide manual Refresh buttons on mobile (`hidden sm:inline-flex`).
