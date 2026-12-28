import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiRequest } from '../services/api'
import { globalT } from '../locales'
import type { Site } from '../types/iam'
import { useViewPrefs } from '../composables/useViewPrefs'
import { useAuthStore } from './auth'

export const useSiteStore = defineStore('sites', () => {
  const sites = ref<Site[]>([])
  // Holds a directly fetched site/sub-site when navigated via deep link before polling refreshes.
  const directSite = ref<Site | null>(null)
  // Track first fetch completion so views show a loading skeleton instead of flashing an empty state on mount.
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref<string | null>(null)
  let pollTimer: number | null = null

  async function fetchSites() {
    loading.value = true
    error.value = null
    try {
      const res = await apiRequest<{ sites: Site[] }>('/api/v1/iam/sites')
      sites.value = res.sites || []
      if (directSite.value) {
        const refreshed = sites.value.find((s) => s.id === directSite.value?.id) ?? null
        directSite.value = refreshed
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : globalT('operator.sitesHome.loadFailed')
    } finally {
      loading.value = false
      loaded.value = true
    }
  }

  async function fetchSingleSite(siteId: string): Promise<Site | null> {
    try {
      const s = await apiRequest<Site>(`/api/v1/iam/sites/${siteId}`)
      directSite.value = s
      return s
    } catch {
      return null
    }
  }

  function startPolling() {
    stopPolling()
    void fetchSites()
    pollTimer = window.setInterval(() => {
      void fetchSites()
    }, 30_000)
  }

  function stopPolling() {
    if (pollTimer !== null) {
      window.clearInterval(pollTimer)
      pollTimer = null
    }
  }

  function reset() {
    stopPolling()
    sites.value = []
    directSite.value = null
    loading.value = false
    loaded.value = false
    error.value = null
  }

  function byId(siteId: string): Site | undefined {
    const found = sites.value.find((s) => s.id === siteId)
    if (found) return found
    if (directSite.value?.id === siteId) return directSite.value
    return undefined
  }

  // Platform Admins and Site Operators can manage both physical sites and their child sub-sites.
  function canOperateSite(siteId: string): boolean {
    const auth = useAuthStore()
    if (auth.isPlatformAdmin) return true
    return byId(siteId)?.role === 'SITE_OPERATOR'
  }

  // Only Platform Admins and Site Operators on the parent site see the "Parent / Sub-Site" prefix.
  function canShowParentName(s?: Site | null): boolean {
    if (!s || s.scopeType !== 'PORTAL' || !s.parentSiteName) return false
    const auth = useAuthStore()
    if (auth.isPlatformAdmin) return true
    if (s.role === 'SITE_OPERATOR') return true
    if (s.parentSiteId && byId(s.parentSiteId)?.role === 'SITE_OPERATOR') return true
    return false
  }

  function displayName(s?: Site | null): string {
    if (!s) return ''
    return canShowParentName(s) ? `${s.parentSiteName} / ${s.name}` : s.name
  }

  function canViewVnc(s?: Site | null): boolean {
    return Boolean(s && s.vncEnabled)
  }

  function canViewWebview(s?: Site | null): boolean {
    return Boolean(s && s.webviewEnabled)
  }

  function canViewHistory(s?: Site | null): boolean {
    return Boolean(s && s.webviewEnabled)
  }

  function canViewAlarms(s?: Site | null): boolean {
    return Boolean(s && s.webviewEnabled)
  }

  function canExportHistory(s?: Site | null): boolean {
    return Boolean(s && s.webviewEnabled)
  }

  function canAckAlarms(s?: Site | null): boolean {
    return Boolean(s && s.webviewEnabled)
  }

  function isVncOnly(s?: Site | null): boolean {
    return Boolean(
      s &&
        canViewVnc(s) &&
        !canViewWebview(s) &&
        !canViewHistory(s) &&
        !canViewAlarms(s),
    )
  }

  function defaultSiteRoute(s?: Site | null, fallbackSiteId?: string): string {
    if (s) {
      return isVncOnly(s) ? `/sites/${s.id}/vnc` : `/sites/${s.id}/overview`
    }
    return fallbackSiteId ? `/sites/${fallbackSiteId}/overview` : '/'
  }

  // Sub-sites whose parent site the user can open too; Preferences can hide them from the site lists.
  const nestedSubSiteIds = computed(() => {
    const ids = new Set(sites.value.map((s) => s.id))
    return new Set(sites.value.filter((s) => s.parentSiteId && ids.has(s.parentSiteId)).map((s) => s.id))
  })
  const { hideSubSites } = useViewPrefs()
  const listedSites = computed(() =>
    hideSubSites.value ? sites.value.filter((s) => !nestedSubSiteIds.value.has(s.id)) : sites.value,
  )

  const hasAnyAlarms = computed(() => sites.value.some((s) => canViewAlarms(s)))

  return {
    sites,
    loading,
    loaded,
    error,
    fetchSites,
    fetchSingleSite,
    startPolling,
    stopPolling,
    reset,
    byId,
    canOperateSite,
    canShowParentName,
    displayName,
    canViewVnc,
    canViewWebview,
    canViewHistory,
    canViewAlarms,
    canExportHistory,
    canAckAlarms,
    isVncOnly,
    defaultSiteRoute,
    nestedSubSiteIds,
    listedSites,
    hasAnyAlarms,
  }
})
