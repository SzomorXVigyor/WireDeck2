# WireDeck2 UI Design Guide

This document defines the canonical UI design system and interaction conventions for WireDeck2 (`frontend/`). Treat it as the source of truth alongside `CLAUDE.md` for all new views, modals, tables, and refinements.

## 1. Design Mode & Philosophy

WireDeck2 is an **Operate-mode** industrial remote-access platform (WireGuard tunnels, Modbus dashboards, WebVNC, history, alarms). The interface exists to help Site Members, Site Operators, and Platform Admins perform accurate, high-stakes operational tasks without friction.

- **Scanability and predictability outrank decoration.** Every screen should feel calm, crisp, and immediately legible under control-room or field-laptop conditions.
- **No AI-slop scaffolding:**
  - Never stack cards inside modals or lists when flat hairline-divided rows belong there.
  - Never add decorative KPI cards. Counts that need attention go into one flat `wd-panel` strip split by hairlines, centered in their cells and colored only above zero (`AlarmKpiStrip`).
  - Never add eyebrows/kickers above headings, decorative gradient text, colored `border-left` stripes, or gratuitous entry animations.
  - Never invent intermediate concepts in user-facing summaries (for example, a renamed import item creates a **New** entry on the site - summarize the actual resulting site state: `New`, `Overwrite`, `Skip`).

## 2. Color & Surface System

WireDeck2 uses a dark-first neutral slate hierarchy with strict semantic color discipline:

| Role | Token / Class | Usage |
|---|---|---|
| Canvas / input wells | `bg-slate-950` | Page background, text inputs, sticky table headers (`bg-slate-950/95`), subtle alternating row surface (`even:bg-slate-950/45`) |
| Page surface | `bg-slate-900/60` | Lists, panels and cards on a page (`wd-list`, `wd-panel`), alternating row surface (`odd:bg-slate-900/35`) |
| Elevated surface | `bg-slate-900` | Dialogs, bottom sheets, sidebar and phone bars |
| Structural border | `border-slate-800` | Modal header/footer dividers, outer edges of lists, panels and cards |
| Interactive & row border | `border-slate-700/80` - `border-slate-700/90` | Input borders, secondary/Cancel button borders, high-contrast row dividers (`divide-y divide-slate-700/80`) |
| Primary text | `text-white` / `text-slate-100` | Headings, active tabs, row titles, input values |
| Secondary text | `text-slate-300` / `text-slate-400` | Column headers, metadata, secondary labels |
| Muted text | `text-slate-500` | Disabled/skipped states, hints, empty states |

**Corners:** `rounded-lg` for lists, panels, cards, buttons and inputs; `rounded-md` inside a framed group; `rounded-xl` for dialogs, banners, empty states and boxed form groups; `rounded-full` only for dots, switches and counts.

### Semantic Accent Budget

Reserve color strictly for actions and real states:

- **Area accent (primary button, active tab and navigation item):** one hue per area, set by the shell as `--wd-accent`.

  | Area | Accent | Primary button |
  |---|---|---|
  | Operator views, sign-in | sky | `bg-sky-500 text-slate-950` |
  | Site management | amber | `bg-amber-500 text-slate-950 hover:bg-amber-400` |
  | Platform admin | indigo | `bg-indigo-500 text-white hover:bg-indigo-400` |

  In platform admin a second creating action beside the primary one uses the same hue as a tint (`border-indigo-500/40 bg-indigo-500/15 text-indigo-200`); on site management pages every creating button is solid amber, and only small add buttons inside a form are tinted. Links from an operator view into site management are amber when they are the main action of an empty state.
- **Warning / Overwrite / Selection (`amber-400` / `amber-500`):** degraded state, warning alarms, overwrite items, selected rows in pickers (`bg-amber-500/[0.09]`).
- **Valid / New / Active (`emerald-400` / `emerald-500`):** Healthy status dots, new entries, active states, completed wizard step checks.
- **Error / Destructive / Blocked (`rose-400` / `rose-500`):** Validation errors, invalid subnets/endpoints, destructive actions, critical alarms.
- **Informational / Auto-dependency (`sky-400` / `sky-300`):** Auto-included cascade dependencies (`bg-sky-500/[0.07]`), informational indicators.

Keep row status indicators quiet: a small `6px` semantic dot + plain text (`wd-state` plus a text color, or `StatusBadge` for a `common.status` value), never a bordered pill on every row. State labels are sentence case (`Active`, not `ACTIVE`). Alarm counts are the only pills: filled for unacknowledged alarms in the navigation, soft (`siteActiveBadgeSoftClass`) for active alarms on a site.

### Light Theme

`html.light` in `style.css` remaps the slate, sky, emerald, amber, rose, indigo and violet variables, so `text-slate-100` turns dark by itself. `text-white` is only remapped as a utility class: inside `@apply` use `text-slate-50` instead, or the text stays white on a light surface. Check every new view in both themes.

## 3. Typography & Numeric Data

- **UI sans font** for all headings, labels, navigation, buttons, and descriptions. The stacks start with Inter and JetBrains Mono, but no font file is shipped, so a device without them shows its system fonts.
- **Monospace (`font-mono tabular-nums`) strictly for real technical data:** IP addresses, ports, CIDRs, Modbus addresses/registers, timestamps, and counters. Never use monospace as visual costume for prose.
- **Fixed, tight type scale:**
  - Page title: `text-lg font-semibold tracking-tight text-white sm:text-xl`
  - Modal / section title: `text-sm font-semibold text-white`
  - Horizontal tabs: `text-[13px] font-medium`
  - Primary body, controls, table rows: `text-xs`
  - Names in phone rows and in the Sites, Overview and VNC lists or cards: `text-sm font-medium` (cards `font-semibold`)
  - Column headers, helper hints, validation errors: `text-[11px]`
- **Alignment:** text beside other text sits on one baseline (`items-baseline`) in the same font and size, for example `Online` and `Active` in a page heading. Where a large number stands beside its label, use `items-baseline` too.

## 4. Layout, Grids & Text-Length Resilience

- **Full-width page roots:** Always use `w-full space-y-5 sm:space-y-6` (never `mx-auto max-w-*`); standard container padding is `p-4 sm:p-5`.
- **Breakpoints:** phone below `sm` (640px), phone shell (top bar + tab bar) below `lg` (1024px), sidebar shell from `lg`.
- **Modal widths matched to task complexity (`BaseModal` `max-width`):**
  - `sm` / `card`: Confirmations (`ConfirmActionModal`, `DeleteConfirmModal`) and single-field prompts; passing `card` fixes width to `max-w-sm` (ignoring `max-width`) and keeps the dialog a centered card on phones.
  - `md`: Simple single-object forms (Device, VNC Target, VPN endpoint, alarm acknowledgement).
  - `lg` / `xl`: Forms with more fields (sub-site, history key, register).
  - `2xl`: Generated configuration text and register file import.
  - `3xl`: 5-tab resource pickers (Sub-site Import, `.vconf` Export).
  - `4xl`: Multi-column configuration and resolution tables (`.vconf` Import wizard).
- **Fixed-track CSS Grid tables (text-length invariant):**
  - Never lay out multi-column interactive rows with `flex-wrap justify-between`, which breaks vertical alignment and wraps controls when names vary in length.
  - Use explicit CSS Grid templates with `minmax(0, 1fr)` for the primary name column and fixed pixel tracks for data and action columns (for example `grid-cols-[minmax(0,1fr)_168px_78px_212px]` for devices and `grid-cols-[minmax(0,1fr)_184px_212px]` for registers/dashboards/history/alarms, keeping an identical right action track across categories).
  - Apply `min-w-0` + `truncate` + `title` tooltips on every variable-length text cell.
  - From `sm` up, wrap dense editing tables inside `overflow-auto` with a minimum inner width (`sm:min-w-[660px]` / `sm:min-w-[540px]`). Below `sm`, stack each row into two short lines (name on its own line, then fields, then the action); nothing scrolls sideways on a phone.
  - Render inline validation errors on a dedicated full-width line below the grid row (`mt-1.5 text-[11px] text-rose-400`) so errors never distort column alignment.
- **Clear row separation:**
  - Use sticky column header bars (`sticky top-0 z-10 border-y border-slate-700/90 bg-slate-950/95`).
  - Separate entries with high-contrast dividers (`divide-y divide-slate-700/80`) plus subtle alternating row surfaces (`odd:bg-slate-900/35 even:bg-slate-950/45`).

## 5. The List Kit

Every page uses the same flat parts as the site import dialog. They are `wd-*` classes in `@layer components` of `style.css`, so a utility class on the element always wins.

| Part | Class / component | Rule |
|---|---|---|
| List surface | `wd-list` | One bordered surface per list: toolbar, table and pagination inside it. No card per item, except the card layout below. |
| Form or facts panel | `wd-panel` + `p-4 sm:p-5` | For forms and `dl` facts. No boxes inside a panel. |
| Page heading | `wd-page-head` | Title and one subtitle left, page actions right. |
| Page actions | `PageActions` | Buttons that belong to the whole page (add, import, export, save). |
| Tabs | `wd-tabs` + `wd-tab` (`wd-page-tabs` for the page strip) | Underline tabs, 13px, mono count after the label. Section tabs of a page (`wd-page-tabs`) get a hairline between each other; site sections and dashboard tabs do not, and no strip has one before its buttons. Add `v-active-tab` so the selected tab stays in view. |
| Toolbar | `wd-toolbar` | Section title or filters left, section actions right. |
| Filter choice | `wd-seg` | Short, exclusive choices separated by a vertical hairline. More than about seven options: `CustomSelect`. |
| Column header | `wd-band` on `thead` | `px-4 py-2 font-medium whitespace-nowrap` on each `th`. |
| Rows | `wd-rows` | Hairline dividers and alternating surface. Cells use `px-4 py-2.5`, or `py-3` when a cell has two lines. |
| Row actions | `wd-actions` around `wd-act` / `wd-act-danger` | One framed group at the right end with a vertical hairline between actions; icon-only buttons need `title` and `aria-label`. |
| State | `wd-state`, `StatusBadge` | Dot plus text, shown once per row. Put text beside it in an `items-baseline` row, in the same font; a `<p>` under it in a table cell is indented to its text. |
| Usage counter | `LimitCount` | `3 / 5 sub-sites`, amber when full, in an `items-baseline` row beside the title (below `lg` in the first toolbar of the list). For sub-sites, VPN endpoints, VPN users and history keys. Other limits are silent: a full list only disables its add buttons, and the numbers are on the Metrics page. |
| Phone row | `ListRow` | See section 6. |

A list has one table for wide screens and one `wd-rows` block with `ListRow` for narrow ones (`wd-rows lg:hidden` next to `hidden lg:block`; `md` for a small table, `xl` for a wide one). Both read the same paginated items.

Section titles are `text-sm font-semibold text-white` without a decorative icon. No uppercase tracked labels.

### Card or List Layout

The **Sites**, site **Overview** and **VNC** pages lead somewhere instead of managing data, so the user can choose cards or a list there. All other pages are lists only.

- `ViewLayoutSwitch` sits at the right end of the page title row, before other buttons that open something. It changes one shared choice for all three pages; cards are the default.
- **Card:** `wd-card-interactive rounded-lg border border-slate-800 bg-slate-900/60 p-4 sm:p-5`, the whole card is the link. Icon tile (`rounded-lg`, `bg-<hue>-500/15 text-<hue>-400`), name, one line of detail, state as `StatusBadge`. The border takes the hue on hover. A degraded or offline site has an amber or rose border and a faint tint.
- **Grid:** `grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4`, then three columns at `xl` (Overview: as many as it has sections, up to four).
- **List:** `wd-list wd-rows` with the same facts in one row. The loading skeleton follows the chosen layout.

### Per-Device Preferences

View choices live in `useViewPrefs` (`localStorage`, `wd2_*` keys, read and written in `try`/`catch`), not on the server. Each one is offered where it takes effect and again in **Preferences** as a `wd-panel` with title, one sentence and a `CustomSelect`.

- **Page layout:** cards or list, see above.
- **Sub-sites:** show (default) or hide sub-sites whose parent site the user can open too. It filters the Sites page and the sidebar through `siteStore.listedSites`; use `siteStore.sites` wherever every site is needed, such as alarm filters and permission checks.

## 6. Phone Layout

- **Management shells:** below `lg` the sidebar (`ShellNav`) is replaced by `MobileTopBar` (back, page name, context) and `MobileTabBar` (up to four main targets plus **More**). The rest sits behind **More** in a `BottomSheet` (which opens from the bottom on phones and as a right-side `26rem` panel from `md` up, with `role="dialog"` and `useFocusTrap`). Sidebar, tab bar and sheet read the same `ShellNavItem` list.
- **Operator shell:** its own top bar shows a colored state dot and the site name (the state text is for screen readers only) and opens the site list in a `BottomSheet`; the tab bar has the site sections, or Sites, Alarms, Profile and Preferences outside a site.
- **Page heading:** `wd-page-head` hides its title below `lg` because the top bar already shows it. Sites, Overview and VNC keep a visible title instead, with the layout switch beside or under it. `PageActions` moves its buttons into the top bar as icon buttons; the label stays for screen readers, so every button needs an icon and its label in a `<span>`. It works in the management shells only.
- **Detail pages** pass `title` and `status` to `PageActions`, so the top bar shows the object's own name and state.
- **Rows:** `ListRow` shows the name on line 1, two or three key facts on line 2 and the state at the end. Tapping opens a sheet with all facts (`wd-facts`) and all row actions as full-width buttons (`wd-sheet-btn`, `wd-sheet-btn-danger`). Pass `to` when the row only leads to a page. Put `data-keep-open` on an action whose result is visible in the sheet.
- **Nothing is dropped:** every action and fact of the table row is in the sheet.
- **Edges:** below `sm`, page-level lists and panels run edge to edge, and the first one starts directly under the top bar.
- **Dialogs:** `BaseModal` fills the screen below `sm`. Short confirmations and single inputs pass `card` and stay centered cards.
- **Touch:** targets are at least 40px high (`h-10`), 44px in sheets. No hover-only control.
- **Toasts** sit above the tab bar.

## 7. Navigation, Tabs & Modal Footer Ergonomics

- **Tabs everywhere:** the same underline tab bar in pages and modals, with a tabular count (`selected/total` in pickers), instead of heavy pill buttons. The underline takes the area accent (section 2).
- **Multi-stage wizard stepper:** Keep it minimal and anchored directly beneath the modal header (`Select` -> `Configure` -> `Summary`), with 20px step markers (emerald check when completed, amber fill when active, slate border when upcoming).
- **Modal footer button placement:**
  - **Far left:** `Cancel` with a visible border (`border border-slate-700/90 bg-slate-900/60 text-slate-300 hover:border-slate-600 hover:bg-slate-800 hover:text-white`).
  - **Far right (grouped together):** Secondary step navigation (`Back` / `Change File`, bordered) directly adjacent to the primary action button (`Next` / `Summary` / `Import` / `Export`) in the area accent.

## 8. Standard Form Controls & Shared Validation

Always reuse the shared input components and validators rather than raw HTML inputs:

- **Modals:** `components/BaseModal.vue` (dialog role, focus trap, Escape, teleported backdrop), with a scrolling body and a fixed footer in its slot.
  - A dialog that cannot use it (tile editor, VNC session) needs `role="dialog"` (or `role="alertdialog"` for urgent prompts), `aria-modal="true"`, `aria-labelledby` and `useFocusTrap`. Never add another `keydown` listener for Escape or Tab: only the topmost dialog may react.
  - A dropdown inside a dialog closes itself on Escape in the capture phase, stops the event and returns focus to its button. If its popup is teleported and holds an input or buttons to tab through, mark the popup with `data-popup`.
- **Load errors:** `components/LoadErrorBanner.vue` (`message`, optional `title`, `@retry`) in place of the content that failed to load.
- **Site status banners:** `components/SiteStatusBanner.vue` (`:site`, `page: 'siteOverview' | 'vnc'`) for `INACTIVE`, `DEGRADED`, `OFFLINE`, and `UNKNOWN` site warnings.
- **Error toasts:** `toast.error(error or text, title)`. Always pass a translated title; it is also the text when the error has none.
- **Site services:** `SITE_SERVICES` in `utils/siteServices.ts` is the only list of services (name, color, description).
- **Dropdowns:** `components/CustomSelect.vue` (never native `<select>`).
- **Site device / target IP fields:** `components/HostIpInput.vue` + `validateIpAddress` from `utils/validation.ts`.
  - Strips pasted CIDR suffixes automatically.
  - On `MANAGED` VPN sites, offers the teleported combobox of enabled `SITE` / `MANAGEMENT` VPN endpoints (`GET /api/v1/iam/sites/{id}/operator/vpn/peers`).
  - Device import on `MANAGED` VPN sites must only accept existing enabled VPN endpoint IPs (validated identically on frontend and backend via `wireguard.ContainsHost`); on `EXTERNAL` VPN sites, device IPs must fall inside the site's allowed LAN subnets.
- **Numeric / Port fields:** `components/NumericTextInput.vue` + `validatePort` / `validateIntegerRange` / `validateNumberRange` from `utils/validation.ts` (never raw `<input type="number">`, which suffers from accidental scroll-wheel increments and inconsistent decimal handling).
- **Post-async parent reloads:** Pass callback props (`onReload`, `onImported`, `onUpdated`) instead of relying on `emit(...)` after an `await`, because unmounting a tab or panel drops Vue events.
- **Uncertain create/import retries:** Use `mayHaveBeenSaved(err)` from `services/api.ts` on non-idempotent create/import requests (network drop or 5xx) to reconcile against server state before retrying instead of blindly sending a duplicate `POST`.

## 9. Localization, Copy & Role Separation

- **100% i18n coverage:** Never hardcode user-facing copy in `.vue` or `.ts` files. Keep `en` and `hu` namespaces in strict 1:1 parity (`pnpm --dir frontend run i18n:check`).
- **Typography hygiene:** ASCII `-` and `_` only (no em-dash or en-dash); never put raw `@` in `vue-i18n` JSON strings.
- **Hungarian conventions:** Idiomatic phrasing, polite `Ön` register, and `Adatpanel` / `adatpanel` (never `Műszerfal`). Keep technical terms untranslated (`WireDeck`, `WireGuard`, `Modbus`, `WebVNC`, `WebView`, `CIDR`, `RouterOS`, `MikroTik`).
- **Role boundary copy:** Never mention Platform Admins, the Platform Admin console, or internal infrastructure names (`Valkey`, `MailGopher`, `WireRelay`, `WireGate`) in copy visible to Site Operators or Site Members.
- **Mobile hygiene:** Touch targets at least `h-10` on mobile (`sm:h-9` on desktop); hide manual Refresh buttons below the desktop shell (`hidden lg:inline-flex`).

## 10. Checklist for a New View

1. Page root `w-full space-y-5 sm:space-y-6`, `wd-page-head`, `PageActions` if the page has its own actions.
2. One `wd-list` per list with toolbar, band, rows, pagination, and a `ListRow` block for narrow screens. Cards only on the three pages in section 5.
3. Loading, empty and error states.
4. Copy in `en` and `hu`; `pnpm --dir frontend run i18n:check` and `type-check` pass.
5. Looked at in 390, 820 and 1440px width, in dark and light theme.
