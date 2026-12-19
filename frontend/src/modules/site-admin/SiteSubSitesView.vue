<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  ArrowRight,
  ExternalLink,
  Minus,
  Monitor,
  Network,
  Plus,
  Share2,
  Sliders,
  Users,
  X,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, PortalSummary } from '../../types/iam'
import { validateOptionalText, validateRequiredText } from '../../utils/validation'
import StatusBadge from '../../components/StatusBadge.vue'

type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface ServiceDef {
  key: ServiceKey
  name: string
  description: string
}

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))

const portals = ref<PortalSummary[]>([])
const loading = ref(false)
const loadError = ref<string | null>(null)

const maxSubSites = computed(() => site.value?.limits?.maxSubSites)
const atSubSiteLimit = computed(
  () => maxSubSites.value !== undefined && portals.value.length >= maxSubSites.value,
)

const serviceDefs = computed<ServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    name: 'WebVNC',
    description: t('siteAdmin.settings.subSite.services.vncDesc'),
  },
  {
    key: 'webviewEnabled',
    name: 'WebView',
    description: t('siteAdmin.settings.subSite.services.webviewDesc'),
  },
])

// Create Sub-Site modal state
const showCreateModal = ref(false)
const creating = ref(false)
const newName = ref('')
const newDesc = ref('')
const newServices = ref<Record<ServiceKey, boolean>>({
  vncEnabled: true,
  webviewEnabled: true,
})
const newActive = ref(true)
const createSubmitted = ref(false)

const createTitleId = `wd-op-create-subsite-${useId()}`
const createModalRef = ref<HTMLElement | null>(null)
const createNameInputRef = ref<HTMLInputElement | null>(null)
let previouslyFocused: HTMLElement | null = null

const newNameErr = computed(() =>
  createSubmitted.value
    ? validateRequiredText(newName.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
    : null,
)
const newDescErr = computed(() =>
  createSubmitted.value
    ? validateOptionalText(newDesc.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
    : null,
)

function openCreateModal() {
  if (atSubSiteLimit.value) return
  createSubmitted.value = false
  newName.value = ''
  newDesc.value = ''
  newServices.value = {
    vncEnabled: Boolean(site.value?.vncEnabled),
    webviewEnabled: Boolean(site.value?.webviewEnabled),
  }
  newActive.value = true
  showCreateModal.value = true
}

function closeCreateModal() {
  if (creating.value) return
  showCreateModal.value = false
}

function toggleNewService(key: ServiceKey) {
  if (!site.value?.[key]) return
  newServices.value = {
    ...newServices.value,
    [key]: !newServices.value[key],
  }
}

watch(showCreateModal, async (open) => {
  if (open) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    createNameInputRef.value?.focus()
  } else if (previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

function onKeydown(e: KeyboardEvent) {
  if (!showCreateModal.value) return
  if (e.key === 'Escape') {
    closeCreateModal()
    return
  }
  if (e.key === 'Tab' && createModalRef.value) {
    const focusables = Array.from(
      createModalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null)
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
}

async function createSubSite() {
  if (!site.value || creating.value) return
  createSubmitted.value = true
  const nErr = validateRequiredText(newName.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(newDesc.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  creating.value = true
  try {
    const created = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${site.value.id}/operator/portals`,
      {
        method: 'POST',
        body: JSON.stringify({
          name: newName.value.trim(),
          description: newDesc.value.trim(),
          vncEnabled: Boolean(site.value.vncEnabled && newServices.value.vncEnabled),
          webviewEnabled: Boolean(site.value.webviewEnabled && newServices.value.webviewEnabled),
          isActive: newActive.value,
        }),
      },
    )
    showCreateModal.value = false
    toast.success(t('siteAdmin.subSites.createModal.createdToast', { name: created.name }))
    await siteStore.fetchSites()
    await router.push(`/sites/${created.id}/manage/settings?tab=endpoints`)
  } catch (err) {
    toast.error(err, t('siteAdmin.subSites.createModal.createFailedToast'))
  } finally {
    creating.value = false
  }
}

async function loadPortals() {
  if (!siteId.value) return
  loading.value = true
  loadError.value = null
  try {
    const res = await apiRequest<{ portals: PortalSummary[] }>(
      `/api/v1/iam/sites/${siteId.value}/operator/portals`,
    )
    portals.value = res.portals || []
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('siteAdmin.subSites.loadErrorToast')
    toast.error(err, t('siteAdmin.subSites.loadErrorToast'))
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadPortals()
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

watch(siteId, loadPortals)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.subSites.title') }}</h1>
          <span
            v-if="maxSubSites !== undefined"
            class="rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
            :class="
              atSubSiteLimit
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                : 'border-slate-700 bg-slate-900 text-slate-300'
            "
          >
            {{ t('siteAdmin.subSites.limitBadge', { used: portals.length, max: maxSubSites }) }}
          </span>
        </div>
        <p class="mt-0.5 text-xs text-slate-400">
          {{
            maxSubSites === 0
              ? t('siteAdmin.subSites.disabledNotice')
              : t('siteAdmin.subSites.subtitle')
          }}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="atSubSiteLimit"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-40 sm:h-9"
          @click="openCreateModal"
        >
          <Plus class="h-4 w-4" aria-hidden="true" />
          {{ t('siteAdmin.subSites.createButton') }}
        </button>
        <RouterLink
          v-if="auth.isPlatformAdmin"
          :to="`/admin/sites/${siteId}?tab=sub-sites`"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
        >
          {{ t('siteAdmin.subSites.manageInAdminConsole') }}
          <ArrowRight class="h-3.5 w-3.5" aria-hidden="true" />
        </RouterLink>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div v-if="loading && portals.length === 0" aria-busy="true" class="grid grid-cols-1 gap-4 xl:grid-cols-2">
      <div
        v-for="idx in 2"
        :key="idx"
        class="h-36 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60"
      />
    </div>

    <!-- Load Error -->
    <div
      v-else-if="loadError && portals.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('siteAdmin.subSites.loadErrorTitle') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadPortals"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="portals.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Share2 class="h-9 w-9 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">
        {{
          site?.name
            ? t('siteAdmin.subSites.emptyTitleNamed', { siteName: site.name })
            : t('siteAdmin.subSites.emptyTitleDefault')
        }}
      </p>
      <p class="mt-1 max-w-md text-xs text-slate-400">
        {{ maxSubSites === 0 ? t('siteAdmin.subSites.disabledNotice') : t('siteAdmin.subSites.emptyDesc') }}
      </p>
      <button
        v-if="!atSubSiteLimit"
        type="button"
        class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
        @click="openCreateModal"
      >
        <Plus class="h-4 w-4" aria-hidden="true" />
        {{ t('siteAdmin.subSites.createButton') }}
      </button>
    </div>

    <!-- Sub-Site Cards -->
    <div v-else class="grid grid-cols-1 gap-4 xl:grid-cols-2">
      <div
        v-for="p in portals"
        :key="p.id"
        class="flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/60 p-4 transition hover:border-slate-700 sm:p-5"
      >
        <div class="space-y-3">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <RouterLink
                  :to="`/sites/${p.id}/manage/settings`"
                  class="truncate text-sm font-semibold text-white transition hover:text-amber-300"
                >
                  {{ p.name }}
                </RouterLink>
                <StatusBadge :status="p.status" size="sm" />
                <span
                  v-if="!p.isActive"
                  class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-400"
                >
                  {{ t('siteAdmin.subSites.inactive') }}
                </span>
              </div>
              <p v-if="p.description" class="mt-1 line-clamp-2 text-xs text-slate-400">
                {{ p.description }}
              </p>
            </div>

            <div class="flex shrink-0 items-center gap-1.5">
              <RouterLink
                :to="`/sites/${p.id}/overview`"
                :title="t('siteAdmin.subSites.openLiveView')"
                :aria-label="t('siteAdmin.subSites.openLiveView')"
                class="inline-flex h-10 items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 text-[11px] font-medium text-slate-200 transition hover:bg-slate-800 sm:h-8 sm:px-2.5"
              >
                <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
                <span class="hidden sm:inline">{{ t('siteAdmin.subSites.liveView') }}</span>
              </RouterLink>
              <RouterLink
                :to="`/sites/${p.id}/manage/settings`"
                class="inline-flex h-10 items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 text-[11px] font-medium text-amber-200 transition hover:bg-amber-500/25 sm:h-8 sm:px-2.5"
              >
                {{ t('siteAdmin.subSites.manage') }}
                <ArrowRight class="h-3.5 w-3.5" aria-hidden="true" />
              </RouterLink>
            </div>
          </div>

          <!-- Quick Operator Section Links -->
          <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
            <RouterLink
              :to="`/sites/${p.id}/manage/settings?tab=endpoints`"
              class="inline-flex min-h-[34px] items-center gap-1 rounded-md border border-slate-700 bg-slate-950/60 px-2.5 py-1 text-slate-300 transition hover:border-amber-500/40 hover:text-white sm:min-h-0 sm:px-2"
            >
              <Network class="h-3 w-3" aria-hidden="true" />
              {{ t('siteAdmin.subSites.endpointsCount', { count: p.endpointCount }) }}
            </RouterLink>
            <RouterLink
              :to="`/sites/${p.id}/manage/members`"
              class="inline-flex min-h-[34px] items-center gap-1 rounded-md border border-slate-700 bg-slate-950/60 px-2.5 py-1 text-slate-300 transition hover:border-amber-500/40 hover:text-white sm:min-h-0 sm:px-2"
            >
              <Users class="h-3 w-3" aria-hidden="true" />
              {{ t('siteAdmin.subSites.membersCount', { count: p.memberCount }) }}
            </RouterLink>
            <RouterLink
              v-if="p.vncEnabled"
              :to="`/sites/${p.id}/manage/vnc-targets`"
              class="inline-flex min-h-[34px] items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 text-emerald-300 transition hover:bg-emerald-500/20 sm:min-h-0 sm:px-2"
            >
              <Monitor class="h-3 w-3" aria-hidden="true" />
              {{ t('siteAdmin.subSites.vncEdgePoints') }}
            </RouterLink>
            <RouterLink
              v-if="p.webviewEnabled"
              :to="`/sites/${p.id}/manage/webview`"
              class="inline-flex min-h-[34px] items-center gap-1 rounded-md border border-sky-500/30 bg-sky-500/10 px-2.5 py-1 text-sky-300 transition hover:bg-sky-500/20 sm:min-h-0 sm:px-2"
            >
              <Sliders class="h-3 w-3" aria-hidden="true" />
              {{ t('siteAdmin.subSites.webviewAndHistory') }}
            </RouterLink>
          </div>
        </div>

        <div class="mt-4 flex flex-wrap items-center gap-4 border-t border-slate-800/80 pt-3 text-[11px] text-slate-400">
          <span class="inline-flex items-center gap-1.5 tabular-nums">
            <Network class="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
            <strong class="text-slate-200">{{ p.endpointCount }}</strong>
            {{ t('siteAdmin.subSites.attachedEndpoints', p.endpointCount) }}
          </span>
          <span class="inline-flex items-center gap-1.5 tabular-nums">
            <Users class="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
            <strong class="text-slate-200">{{ p.memberCount }}</strong>
            {{ t('siteAdmin.subSites.memberCountLabel', p.memberCount) }}
          </span>
        </div>
      </div>
    </div>

    <!-- Create Sub-Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreateModal"
        class="safe-top safe-bottom safe-x fixed inset-0 z-[60] flex items-center justify-center bg-black/75 backdrop-blur-xs"
        @click.self="closeCreateModal"
      >
        <div class="w-full max-w-lg px-4 py-4">
          <div
            ref="createModalRef"
            role="dialog"
            aria-modal="true"
            :aria-labelledby="createTitleId"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
              <div class="min-w-0">
                <h2 :id="createTitleId" class="text-sm font-semibold text-white">
                  {{ t('siteAdmin.subSites.createModal.title') }}
                </h2>
                <p class="mt-0.5 text-xs text-slate-400">
                  {{ t('siteAdmin.subSites.createModal.subtitle') }}
                </p>
              </div>
              <button
                type="button"
                :aria-label="t('siteAdmin.subSites.createModal.closeAria')"
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="closeCreateModal"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createSubSite">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
                <div>
                  <label for="op-create-subsite-name" class="mb-1 block text-xs text-slate-400">
                    {{ t('siteAdmin.settings.subSite.nameLabel') }}
                  </label>
                  <input
                    id="op-create-subsite-name"
                    ref="createNameInputRef"
                    v-model="newName"
                    type="text"
                    maxlength="120"
                    :placeholder="t('siteAdmin.subSites.createModal.namePlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                    :class="newNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  />
                  <p v-if="newNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newNameErr }}</p>
                </div>

                <div>
                  <label for="op-create-subsite-desc" class="mb-1 block text-xs text-slate-400">
                    {{ t('siteAdmin.settings.subSite.descriptionLabel') }}
                  </label>
                  <input
                    id="op-create-subsite-desc"
                    v-model="newDesc"
                    type="text"
                    maxlength="500"
                    :placeholder="t('siteAdmin.settings.subSite.descriptionPlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                    :class="newDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  />
                  <p v-if="newDescErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newDescErr }}</p>
                </div>

                <!-- Dynamic Service List -->
                <div class="space-y-2">
                  <p class="text-xs font-medium text-slate-300">
                    {{ t('siteAdmin.subSites.createModal.servicesTitle') }}
                  </p>
                  <div class="divide-y divide-slate-800/80 overflow-hidden rounded-xl border border-slate-800 bg-slate-950/60">
                    <div
                      v-for="svc in serviceDefs"
                      :key="svc.key"
                      class="flex items-center justify-between gap-3 px-3.5 py-3"
                    >
                      <div class="min-w-0">
                        <div class="flex flex-wrap items-center gap-1.5">
                          <span class="text-xs font-medium text-white">{{ svc.name }}</span>
                          <span
                            v-if="!site?.[svc.key]"
                            class="rounded-full bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300"
                          >
                            {{ t('siteAdmin.settings.subSite.services.disabledOnParent') }}
                          </span>
                        </div>
                        <p class="mt-0.5 text-[11px] text-slate-400">{{ svc.description }}</p>
                      </div>
                      <button
                        type="button"
                        :disabled="!site?.[svc.key]"
                        class="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg border px-2.5 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40"
                        :class="
                          site?.[svc.key] && newServices[svc.key]
                            ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                            : 'border-slate-700 bg-slate-900 text-slate-400 hover:text-slate-200'
                        "
                        @click="toggleNewService(svc.key)"
                      >
                        <Minus v-if="site?.[svc.key] && newServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                        <Plus v-else class="h-3 w-3" aria-hidden="true" />
                        {{
                          site?.[svc.key] && newServices[svc.key]
                            ? t('siteAdmin.settings.subSite.services.enabled')
                            : t('siteAdmin.settings.subSite.services.disabled')
                        }}
                      </button>
                    </div>
                  </div>
                </div>

                <label class="flex cursor-pointer items-center gap-2.5 text-xs text-slate-300">
                  <input
                    v-model="newActive"
                    type="checkbox"
                    class="h-4 w-4 rounded border-slate-600 bg-slate-950 text-amber-500 focus:ring-amber-500"
                  />
                  <span>{{ t('siteAdmin.subSites.createModal.activeImmediately') }}</span>
                </label>
              </div>

              <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-end">
                <button
                  type="button"
                  :disabled="creating"
                  class="inline-flex h-10 w-full items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9 sm:w-auto"
                  @click="closeCreateModal"
                >
                  {{ t('common.actions.cancel') }}
                </button>
                <button
                  type="submit"
                  :disabled="creating"
                  class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9 sm:w-auto"
                >
                  {{ creating ? t('siteAdmin.subSites.createModal.creating') : t('siteAdmin.subSites.createButton') }}
                </button>
              </div>
            </form>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
