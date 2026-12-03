import { defineStore } from 'pinia'
import { ref } from 'vue'
import { apiRequest } from '../services/api'
import type { Site } from '../types/iam'
import { useAuthStore } from './auth'

export const useSiteStore = defineStore('sites', () => {
  const sites = ref<Site[]>([])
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
    } catch (err) {
      error.value = err instanceof Error ? err.message : 'Failed to load sites'
    } finally {
      loading.value = false
      loaded.value = true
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
    loading.value = false
    loaded.value = false
    error.value = null
  }

  function byId(siteId: string): Site | undefined {
    return sites.value.find((s) => s.id === siteId)
  }

  // Platform Admins hold no explicit site_memberships rows and act as site operators implicitly across all sites.
  function canOperateSite(siteId: string): boolean {
    const auth = useAuthStore()
    if (auth.isPlatformAdmin) return true
    return byId(siteId)?.role === 'SITE_OPERATOR'
  }

  return {
    sites,
    loading,
    loaded,
    error,
    fetchSites,
    startPolling,
    stopPolling,
    reset,
    byId,
    canOperateSite,
  }
})
