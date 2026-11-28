import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiRequest } from '../services/api'

interface LegalConfigResponse {
  privacyPolicyUrl?: string
  termsOfServiceUrl?: string
  inlineView?: boolean
}

export interface LegalDocumentResponse {
  doc: 'privacy' | 'terms'
  title: string
  content: string
  contentType: string
  sourceUrl: string
  fetchedAt: string
}

export const useLegalStore = defineStore('legal', () => {
  const privacyPolicyUrl = ref('')
  const termsOfServiceUrl = ref('')
  const inlineView = ref(false)
  const loaded = ref(false)
  let inflight: Promise<void> | null = null

  const hasLegalDocs = computed(
    () => privacyPolicyUrl.value.length > 0 || termsOfServiceUrl.value.length > 0,
  )

  const privacyLinkHref = computed(() => {
    if (!privacyPolicyUrl.value) return ''
    return inlineView.value ? '/legal/privacy' : privacyPolicyUrl.value
  })

  const termsLinkHref = computed(() => {
    if (!termsOfServiceUrl.value) return ''
    return inlineView.value ? '/legal/terms' : termsOfServiceUrl.value
  })

  async function load(): Promise<void> {
    if (loaded.value) return
    if (inflight) return inflight

    inflight = (async () => {
      try {
        const res = await apiRequest<LegalConfigResponse>('/api/v1/iam/legal', {
          skipAuth: true,
        })
        privacyPolicyUrl.value = (res?.privacyPolicyUrl || '').trim()
        termsOfServiceUrl.value = (res?.termsOfServiceUrl || '').trim()
        inlineView.value = Boolean(res?.inlineView)
      } catch {
        privacyPolicyUrl.value = ''
        termsOfServiceUrl.value = ''
        inlineView.value = false
      } finally {
        loaded.value = true
        inflight = null
      }
    })()

    return inflight
  }

  async function fetchDocument(doc: 'privacy' | 'terms'): Promise<LegalDocumentResponse> {
    return apiRequest<LegalDocumentResponse>(`/api/v1/iam/legal/${doc}`, {
      skipAuth: true,
    })
  }

  return {
    privacyPolicyUrl,
    termsOfServiceUrl,
    inlineView,
    loaded,
    hasLegalDocs,
    privacyLinkHref,
    termsLinkHref,
    load,
    fetchDocument,
  }
})
