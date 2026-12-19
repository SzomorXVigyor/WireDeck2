<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  ArrowRight,
  ExternalLink,
  Monitor,
  Network,
  Plus,
  Share2,
  Sliders,
  Users,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, PortalSummary } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import SubSiteCreateModal from '../../components/subsite/SubSiteCreateModal.vue'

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
const showCreateModal = ref(false)

const maxSubSites = computed(() => site.value?.limits?.maxSubSites)
const atSubSiteLimit = computed(
  () => maxSubSites.value !== undefined && portals.value.length >= maxSubSites.value,
)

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

async function handleCreated(created: PortalDetail) {
  showCreateModal.value = false
  await router.push(`/sites/${created.id}/manage/settings?tab=endpoints`)
}

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadPortals()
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
          @click="showCreateModal = true"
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
        @click="showCreateModal = true"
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

    <SubSiteCreateModal
      :open="showCreateModal"
      :site="site"
      api-scope="operator"
      accent="amber"
      @close="showCreateModal = false"
      @created="handleCreated"
    />
  </div>
</template>
