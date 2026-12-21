import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../stores/auth'
import { useSiteStore } from '../stores/sites'

// Eagerly loaded: Auth views & Service/Member Surface
import LoginView from '../views/auth/LoginView.vue'
import AcceptInviteView from '../views/auth/AcceptInviteView.vue'
import ForgotPasswordView from '../views/auth/ForgotPasswordView.vue'
import ResetPasswordView from '../views/auth/ResetPasswordView.vue'
import PasswordChangedView from '../views/auth/PasswordChangedView.vue'
import OperatorLayout from '../layouts/OperatorLayout.vue'
import SitesHomeView from '../modules/operator/SitesHomeView.vue'
import SiteOverviewView from '../modules/operator/SiteOverviewView.vue'
import ProfileView from '../modules/operator/ProfileView.vue'
import PreferencesView from '../modules/operator/PreferencesView.vue'

// Restrict ID route parameters to canonical UUIDs so crafted links cannot traverse API paths.
const UUID = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    // Public auth routes
    { path: '/login', name: 'login', component: LoginView, meta: { public: true } },
    { path: '/accept-invite', name: 'accept-invite', component: AcceptInviteView, meta: { public: true } },
    { path: '/forgot-password', name: 'forgot-password', component: ForgotPasswordView, meta: { public: true } },
    { path: '/reset-password', name: 'reset-password', component: ResetPasswordView, meta: { public: true } },
    { path: '/password-changed', name: 'password-changed', component: PasswordChangedView, meta: { public: true } },
    {
      path: '/legal/:doc(privacy|terms)',
      name: 'legal-document',
      component: () => import('../views/auth/LegalDocumentView.vue'),
      meta: { public: true },
    },

    // Surface 1: Site Services Shell (Site Member, Site Operator, Platform Admin)
    {
      path: '/',
      component: OperatorLayout,
      meta: { requiresAuth: true },
      children: [
        { path: '', name: 'home', component: SitesHomeView },
        { path: 'profile', name: 'profile', component: ProfileView },
        { path: 'preferences', name: 'preferences', component: PreferencesView },
        { path: 'profile/preferences', redirect: '/preferences' },
        {
          path: 'alarms',
          name: 'global-alarms',
          component: () => import('../modules/operator/alarms/AlarmCenterView.vue'),
        },
        { path: `sites/:siteId(${UUID})/overview`, name: 'site-overview', component: SiteOverviewView },
        {
          path: `sites/:siteId(${UUID})/webview`,
          name: 'site-webview',
          component: () => import('../modules/operator/WebView.vue'),
          meta: { requireCap: 'webview' },
        },
        {
          path: `sites/:siteId(${UUID})/webview/:dashboardId(${UUID})`,
          name: 'site-webview-dashboard',
          component: () => import('../modules/operator/WebView.vue'),
          meta: { requireCap: 'webview' },
        },
        {
          path: `sites/:siteId(${UUID})/vnc`,
          name: 'site-vnc',
          component: () => import('../modules/operator/VncView.vue'),
          meta: { requireCap: 'vnc' },
        },
        {
          path: `sites/:siteId(${UUID})/history`,
          name: 'site-history',
          component: () => import('../modules/operator/history/HistoryView.vue'),
          meta: { requireCap: 'history' },
        },
        {
          path: `sites/:siteId(${UUID})/alarms`,
          name: 'site-alarms',
          component: () => import('../modules/operator/alarms/AlarmCenterView.vue'),
          meta: { requireCap: 'alarms' },
        },
      ],
    },

    // Standalone full-viewport VNC console tab (opened in a new tab from VNC cards)
    {
      path: `/sites/:siteId(${UUID})/vnc/:targetId(${UUID})`,
      name: 'site-vnc-session',
      component: () => import('../modules/operator/VncSessionView.vue'),
      meta: { requiresAuth: true, requireCap: 'vnc' },
    },

    // Surface 2: Site Operator Workspace (lazy-loaded chunk - Members, VNC edge points, WebView pages, Sub-Sites)
    // Never exposes WireGuard config or site-level feature flags.
    {
      path: `/sites/:siteId(${UUID})/manage`,
      component: () => import('../layouts/SiteAdminLayout.vue'),
      meta: { requiresAuth: true, requiresSiteOperator: true },
      children: [
        { path: '', redirect: (to) => `/sites/${to.params.siteId}/manage/settings` },
        {
          path: 'settings',
          name: 'site-operator-settings',
          component: () => import('../modules/site-admin/settings/SiteSettingsPage.vue'),
        },
        {
          path: 'tunnel',
          redirect: (to) => `/sites/${to.params.siteId}/manage/settings`,
        },
        {
          path: 'vpn',
          name: 'site-operator-vpn',
          component: () => import('../modules/site-admin/SiteVpnView.vue'),
        },
        {
          path: 'members',
          name: 'site-operator-members',
          component: () => import('../modules/site-admin/SiteSettingsView.vue'),
        },
        {
          path: 'sub-sites',
          name: 'site-operator-sub-sites',
          component: () => import('../modules/site-admin/SiteSubSitesView.vue'),
        },
        {
          path: 'vnc-targets',
          name: 'site-operator-vnc',
          component: () => import('../modules/site-admin/vnc/SiteVncTargetsView.vue'),
        },
        {
          path: 'webview',
          name: 'site-operator-webview',
          component: () => import('../modules/site-admin/webview/SiteWebViewManageView.vue'),
        },
        {
          path: 'webview/alarms/new',
          name: 'site-operator-alarm-new',
          component: () => import('../modules/site-admin/alarms/SiteAlarmRuleView.vue'),
        },
        {
          path: `webview/alarms/:ruleId(${UUID})`,
          name: 'site-operator-alarm-edit',
          component: () => import('../modules/site-admin/alarms/SiteAlarmRuleView.vue'),
        },
        {
          path: `webview/alarms/:ruleId(${UUID})/email`,
          redirect: (to) => ({
            path: `/sites/${to.params.siteId}/manage/webview/alarms/${to.params.ruleId}`,
            query: { tab: 'email' },
          }),
        },
        {
          path: 'metrics',
          name: 'site-operator-metrics',
          component: () => import('../modules/site-admin/SiteMetricsView.vue'),
        },
        {
          path: 'audit-logs',
          name: 'site-operator-audit-logs',
          component: () => import('../modules/site-admin/audit/SiteAuditLogsView.vue'),
        },
      ],
    },

    // Surface 3: Platform Admin Console (lazy-loaded chunk - Sites, Features, WireGuard, Users, Runners)
    {
      path: '/admin',
      component: () => import('../layouts/PlatformAdminLayout.vue'),
      meta: { requiresAuth: true, requiresPlatformAdmin: true },
      children: [
        { path: '', redirect: '/admin/sites' },
        {
          path: 'sites',
          name: 'admin-sites',
          component: () => import('../modules/platform-admin/AdminSitesView.vue'),
        },
        {
          path: `sites/:siteId(${UUID})`,
          name: 'admin-site-detail',
          component: () => import('../modules/platform-admin/AdminSiteDetailView.vue'),
        },
        {
          path: `sites/:siteId(${UUID})/sub-sites/:portalId(${UUID})`,
          name: 'admin-sub-site-detail',
          component: () => import('../modules/platform-admin/AdminSubSiteDetailView.vue'),
        },
        {
          path: 'users',
          name: 'admin-users',
          component: () => import('../modules/platform-admin/AdminUsersView.vue'),
        },
        {
          path: 'runners',
          name: 'admin-runners',
          component: () => import('../modules/platform-admin/AdminRunnersView.vue'),
        },
        {
          path: `runners/:siteId(${UUID})`,
          name: 'admin-runner-detail',
          component: () => import('../modules/platform-admin/AdminRunnerDetailView.vue'),
        },
        {
          path: 'vpn-servers',
          name: 'admin-vpn-servers',
          component: () => import('../modules/platform-admin/AdminVpnServersView.vue'),
        },
        {
          path: 'nodes',
          name: 'admin-nodes',
          component: () => import('../modules/platform-admin/AdminNodesView.vue'),
        },
        {
          path: 'profile',
          name: 'admin-profile',
          component: ProfileView,
        },
        {
          path: 'preferences',
          name: 'admin-preferences',
          component: PreferencesView,
        },
      ],
    },

    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

// Enforces auth, platform-admin, site-operator, and per-site feature flags; hydrates siteStore on direct deep links.
router.beforeEach(async (to, from) => {
  const auth = useAuthStore()
  if (!auth.initialized) {
    await auth.init()
  }

  if (to.meta.public) {
    if (auth.isAuthenticated && to.name === 'login') {
      return { name: 'home' }
    }
    return true
  }

  if (!auth.isAuthenticated) {
    return { name: 'login', query: { redirect: to.fullPath } }
  }

  if (to.meta.requiresPlatformAdmin && !auth.isPlatformAdmin) {
    return { name: 'home' }
  }

  // Land directly on the only site after sign-in or a fresh page load; the All Sites menu stays reachable.
  if (to.name === 'home' && (!from.name || from.name === 'login')) {
    const sites = useSiteStore()
    if (!sites.loaded) {
      await sites.fetchSites()
    }
    if (sites.sites.length === 1) {
      return { path: sites.defaultSiteRoute(sites.sites[0]), replace: true }
    }
  }

  const siteId = typeof to.params.siteId === 'string' ? to.params.siteId : undefined
  if (siteId) {
    const sites = useSiteStore()
    if (sites.sites.length === 0) {
      await sites.fetchSites()
    }
    let site = sites.byId(siteId)
    if (!site) {
      site = (await sites.fetchSingleSite(siteId)) ?? undefined
    }
    if (!site && !auth.isPlatformAdmin) {
      return { name: 'home' }
    }
    if (to.meta.requiresSiteOperator && !sites.canOperateSite(siteId)) {
      return { name: site && sites.isVncOnly(site) ? 'site-vnc' : 'site-overview', params: { siteId } }
    }
    if (to.name === 'site-overview' && site && sites.isVncOnly(site)) {
      return { name: 'site-vnc', params: { siteId }, replace: true }
    }
    const cap = to.meta.requireCap as 'vnc' | 'webview' | 'history' | 'alarms' | undefined
    if (cap && site) {
      const allowed =
        (cap === 'vnc' && sites.canViewVnc(site)) ||
        (cap === 'webview' && sites.canViewWebview(site)) ||
        (cap === 'history' && sites.canViewHistory(site)) ||
        (cap === 'alarms' && sites.canViewAlarms(site))
      if (!allowed) {
        return { name: sites.isVncOnly(site) ? 'site-vnc' : 'site-overview', params: { siteId } }
      }
    }
  }

  return true
})

export default router
