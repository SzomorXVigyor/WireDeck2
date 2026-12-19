<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Activity, AlertTriangle, ArrowLeft, Layers, Settings, ShieldCheck } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useLocaleStore } from '../../../stores/locale'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { PortalDetail, Site } from '../../../types/iam'
import { formatDateTime } from '../../../utils/format'
import { validateOptionalText, validateRequiredText } from '../../../utils/validation'
import StatusBadge from '../../../components/StatusBadge.vue'
import SubSiteServicesList from '../../../components/subsite/SubSiteServicesList.vue'
import SubSiteEndpointsPanel from '../../../components/subsite/SubSiteEndpointsPanel.vue'
import SubSiteLifecyclePanel from '../../../components/subsite/SubSiteLifecyclePanel.vue'

type SubSiteTab = 'general' | 'services' | 'endpoints'

const props = defineProps<{
  site: Site
}>()

const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const localeStore = useLocaleStore()
const toast = useToastStore()
const { t } = useI18n()

const parentSiteId = computed(() => props.site.parentSiteId || '')

function parseTab(val: unknown): SubSiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'services' || s === 'endpoints') return s
  return 'general'
}

const activeTab = ref<SubSiteTab>(parseTab(route.query.tab))

const tabs = computed<{ id: SubSiteTab; label: string; icon: typeof Settings }[]>(() => [
  { id: 'general', label: t('siteAdmin.settings.subSite.tabs.general'), icon: Settings },
  { id: 'services', label: t('siteAdmin.settings.subSite.tabs.services'), icon: Layers },
  { id: 'endpoints', label: t('siteAdmin.settings.subSite.tabs.endpoints'), icon: ShieldCheck },
])

function setTab(tab: SubSiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) activeTab.value = next
  },
)

const portal = ref<PortalDetail | null>(null)
const loading = ref(false)
const loadError = ref<string | null>(null)

const nameDraft = ref('')
const descDraft = ref('')
const formTouched = ref(false)
const formSubmitted = ref(false)
const savingGeneral = ref(false)

const nameErr = computed(() =>
  formSubmitted.value || formTouched.value
    ? validateRequiredText(nameDraft.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
    : null,
)
const descErr = computed(() =>
  formSubmitted.value || formTouched.value
    ? validateOptionalText(descDraft.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
    : null,
)

async function loadPortal() {
  if (!parentSiteId.value || !props.site.id) return
  loading.value = true
  loadError.value = null
  try {
    const res = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${props.site.id}`,
    )
    portal.value = res
    if (!formTouched.value) {
      nameDraft.value = res.name
      descDraft.value = res.description || ''
    }
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : t('siteAdmin.settings.subSite.toasts.loadFailed')
    toast.error(e, t('siteAdmin.settings.subSite.toasts.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function saveGeneral() {
  if (!portal.value || !parentSiteId.value || savingGeneral.value) return
  formSubmitted.value = true
  const nErr = validateRequiredText(nameDraft.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(descDraft.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingGeneral.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${portal.value.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: nameDraft.value.trim(),
          description: descDraft.value.trim(),
        }),
      },
    )
    portal.value = updated
    nameDraft.value = updated.name
    descDraft.value = updated.description || ''
    formTouched.value = false
    formSubmitted.value = false
    toast.success(t('siteAdmin.settings.subSite.toasts.saved', { name: updated.name }))
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.saveFailed'))
  } finally {
    savingGeneral.value = false
  }
}

function handlePortalUpdated(updated: PortalDetail) {
  portal.value = updated
}

async function handlePortalDeleted() {
  await router.push(`/sites/${parentSiteId.value}/manage/sub-sites`)
}

watch(
  () => [props.site.id, parentSiteId.value],
  () => {
    portal.value = null
    loadError.value = null
    formTouched.value = false
    formSubmitted.value = false
    void loadPortal()
  },
)

onMounted(() => {
  void loadPortal()
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top Header & Parent Breadcrumb -->
    <div class="space-y-1.5">
      <div v-if="parentSiteId" class="flex flex-wrap items-center gap-2 text-xs text-slate-400">
        <RouterLink
          :to="`/sites/${parentSiteId}/manage/sub-sites`"
          class="inline-flex items-center gap-1 text-slate-400 transition hover:text-amber-300"
        >
          <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
          {{ site.parentSiteName || t('siteAdmin.tunnel.parentSite') }}
        </RouterLink>
        <span class="text-slate-600">/</span>
        <span class="text-slate-300">{{ t('siteAdmin.subSites.title') }}</span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ portal?.name || site.name }}
        </h1>
        <StatusBadge :status="portal?.status || site.status" size="sm" />
        <span
          class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
        >
          {{ (portal ? portal.isActive : site.isActive) ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
        </span>
        <span
          v-if="portal?.webviewEnabled"
          class="hidden rounded bg-sky-500/15 px-1.5 py-0.5 text-[11px] font-medium text-sky-300 sm:inline-flex"
        >
          WebView
        </span>
        <span
          v-if="portal?.vncEnabled"
          class="hidden rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-300 sm:inline-flex"
        >
          WebVNC
        </span>
      </div>
    </div>

    <!-- Sub-Site Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" :aria-label="t('siteAdmin.settings.subSite.tabsAria')" class="flex min-w-max items-center gap-1">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          class="inline-flex min-h-11 items-center gap-1.5 border-b-2 px-3.5 py-2.5 text-xs font-medium transition sm:min-h-10"
          :class="
            activeTab === tab.id
              ? 'border-amber-400 text-white'
              : 'border-transparent text-slate-400 hover:border-slate-700 hover:text-slate-200'
          "
          @click="setTab(tab.id)"
        >
          <component :is="tab.icon" class="h-3.5 w-3.5" aria-hidden="true" />
          {{ tab.label }}
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && !portal" aria-busy="true" class="space-y-4">
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-36 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Load error -->
    <div
      v-else-if="loadError && !portal"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('siteAdmin.settings.subSite.unableToLoad') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadPortal"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="portal">
      <!-- General & Tunnel Tab -->
      <div v-if="activeTab === 'general'" class="space-y-5">
        <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.generalTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.settings.subSite.generalDesc') }}</p>
          </div>

          <form novalidate class="space-y-3" @submit.prevent="saveGeneral">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label for="operator-subsite-name" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.nameLabel') }}
                </label>
                <input
                  id="operator-subsite-name"
                  v-model="nameDraft"
                  type="text"
                  maxlength="120"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="nameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  @blur="formTouched = true"
                />
                <p v-if="nameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ nameErr }}</p>
              </div>
              <div>
                <label for="operator-subsite-desc" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.descriptionLabel') }}
                </label>
                <input
                  id="operator-subsite-desc"
                  v-model="descDraft"
                  type="text"
                  maxlength="500"
                  :placeholder="t('siteAdmin.settings.subSite.descriptionPlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="descErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  @blur="formTouched = true"
                />
                <p v-if="descErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ descErr }}</p>
              </div>
            </div>
            <div>
              <button
                type="submit"
                :disabled="savingGeneral"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9"
              >
                {{ savingGeneral ? t('siteAdmin.settings.saving') : t('siteAdmin.settings.subSite.saveSettings') }}
              </button>
            </div>
          </form>

          <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.parentSite') }}</dt>
              <dd class="mt-1 truncate">
                <RouterLink
                  :to="`/sites/${portal.siteId}/manage/sub-sites`"
                  class="font-medium text-amber-300 hover:text-amber-200 hover:underline"
                >
                  {{ portal.parentSiteName || portal.siteId }}
                </RouterLink>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.settings.subSite.slug') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ portal.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.settings.createdAt') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(portal.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <!-- Tunnel Status -->
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 text-sm font-semibold text-white">
              <Activity class="h-4 w-4 text-amber-400" aria-hidden="true" />
              {{ t('siteAdmin.tunnel.statusTitle') }}
            </div>
            <StatusBadge :status="site.status" size="sm" />
          </div>

          <dl class="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 sm:gap-4 lg:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteRole') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ site.role }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.handshakeState') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ site.handshakeState }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.lastHandshake') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">
                {{ site.lastHandshakeAt ? new Date(site.lastHandshakeAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.tunnel.never') }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.attachedVpnEndpoints') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ portal.endpoints.length }}</dd>
            </div>
          </dl>
        </section>

        <SubSiteLifecyclePanel
          :portal="portal"
          :parent-site-id="parentSiteId"
          api-scope="operator"
          :on-updated="handlePortalUpdated"
          :on-deleted="handlePortalDeleted"
        />
      </div>

      <!-- Services Tab -->
      <div v-else-if="activeTab === 'services'" class="space-y-4">
        <SubSiteServicesList
          :portal="portal"
          :parent-site-id="parentSiteId"
          api-scope="operator"
          :on-updated="handlePortalUpdated"
        />
      </div>

      <!-- VPN Endpoints Tab -->
      <div v-else-if="activeTab === 'endpoints'">
        <SubSiteEndpointsPanel
          :portal="portal"
          :parent-site-id="parentSiteId"
          api-scope="operator"
          accent="amber"
          :on-updated="handlePortalUpdated"
        />
      </div>
    </template>
  </div>
</template>
