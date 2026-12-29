import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiRequest } from '../services/api'
import type { PublicConfig } from '../types/iam'

export const usePublicConfigStore = defineStore('publicConfig', () => {
  const supportEmail = ref('')
  const environment = ref('production')
  const loaded = ref(false)
  let inflight: Promise<void> | null = null

  const isProduction = computed(() => environment.value === 'production')
  const isSandbox = computed(() => loaded.value && !isProduction.value)

  async function load(): Promise<void> {
    if (loaded.value) return
    if (inflight) return inflight

    inflight = (async () => {
      try {
        const res = await apiRequest<PublicConfig>('/api/v1/iam/public-config', {
          skipAuth: true,
        })
        supportEmail.value = (res?.supportEmail || '').trim()
        const env = (res?.environment || '').trim().toLowerCase()
        environment.value = env || 'production'
      } catch {
        supportEmail.value = ''
        environment.value = 'production'
      } finally {
        loaded.value = true
        inflight = null
      }
    })()

    return inflight
  }

  return {
    supportEmail,
    environment,
    loaded,
    isProduction,
    isSandbox,
    load,
  }
})
