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
import ListRow from '../../components/ListRow.vue'
import PageActions from '../../components/PageActions.vue'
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
    <div class="wd-page-head">
      <div>
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.subSites.title') }}</h1>
          <span
            v-if="maxSubSites !== undefined"
            class="hidden font-mono text-xs tabular-nums lg:inline"
            :class="
              atSubSiteLimit
                ? 'text-amber-200'
                : 'text-slate-300'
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

      <PageActions>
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
      </PageActions>
    </div>

    <!-- Loading Skeleton -->
    <div v-if="loading && portals.length === 0" aria-busy="true" class="h-44 animate-pulse wd-panel" />

    <!-- Load Error -->
    <div
      v-else-if="loadError && portals.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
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

    <div v-else class="wd-list">
      <p
        v-if="maxSubSites !== undefined"
        class="border-b border-slate-800/80 px-4 py-2.5 text-xs tabular-nums lg:hidden"
        :class="atSubSiteLimit ? 'text-amber-200' : 'text-slate-400'"
      >
        {{ t('siteAdmin.subSites.limitBadge', { used: portals.length, max: maxSubSites }) }}
      </p>
      <div class="wd-rows lg:hidden">
        <ListRow v-for="p in portals" :key="p.id" :title="p.name">
          <template #meta>
            <span v-if="!p.isActive" class="shrink-0">{{ t('siteAdmin.subSites.inactive') }}</span>
            <span class="truncate tabular-nums">
              {{ t('siteAdmin.subSites.endpointsCount', { count: p.endpointCount }) }}, {{ t('siteAdmin.subSites.membersCount', { count: p.memberCount }) }}
            </span>
          </template>
          <template #aside>
            <StatusBadge :status="p.status" class="shrink-0" />
          </template>
          <dl class="wd-facts">
            <p v-if="p.description" class="py-2.5 text-xs text-slate-400">{{ p.description }}</p>
            <div>
              <dt>{{ t('siteAdmin.subSites.table.status') }}</dt>
              <dd>
                <StatusBadge :status="p.status" />
                <span v-if="!p.isActive" class="ml-2 text-xs text-slate-400">{{ t('siteAdmin.subSites.inactive') }}</span>
              </dd>
            </div>
          </dl>
          <template #actions>
            <RouterLink :to="`/sites/${p.id}/manage/settings`" class="wd-sheet-btn">
              <ArrowRight class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.manage') }}
            </RouterLink>
            <RouterLink :to="`/sites/${p.id}/overview`" class="wd-sheet-btn">
              <ExternalLink class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.openLiveView') }}
            </RouterLink>
            <RouterLink :to="`/sites/${p.id}/manage/settings?tab=endpoints`" class="wd-sheet-btn">
              <Network class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.endpointsCount', { count: p.endpointCount }) }}
            </RouterLink>
            <RouterLink :to="`/sites/${p.id}/manage/members`" class="wd-sheet-btn">
              <Users class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.membersCount', { count: p.memberCount }) }}
            </RouterLink>
            <RouterLink :to="`/sites/${p.id}/manage/vnc-targets`" class="wd-sheet-btn" v-if="p.vncEnabled">
              <Monitor class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.vncEdgePoints') }}
            </RouterLink>
            <RouterLink :to="`/sites/${p.id}/manage/webview`" class="wd-sheet-btn" v-if="p.webviewEnabled">
              <Sliders class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.subSites.webviewAndHistory') }}
            </RouterLink>
          </template>
        </ListRow>
      </div>

      <div class="hidden overflow-x-auto lg:block">
        <table class="w-full text-left text-xs">
          <thead class="wd-band">
            <tr>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.subSites.table.name') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.subSites.table.status') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium text-right">{{ t('siteAdmin.subSites.table.endpoints') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium text-right">{{ t('siteAdmin.subSites.table.members') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.subSites.table.services') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium text-right">{{ t('siteAdmin.members.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="wd-rows">
            <tr v-for="p in portals" :key="p.id">
              <td class="px-4 py-2.5">
                <RouterLink
                  :to="`/sites/${p.id}/manage/settings`"
                  class="font-medium text-white transition hover:text-amber-300"
                >
                  {{ p.name }}
                </RouterLink>
                <p v-if="p.description" class="mt-0.5 line-clamp-2 max-w-md text-slate-400">{{ p.description }}</p>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5">
                <StatusBadge :status="p.status" />
                <span v-if="!p.isActive" class="ml-2 text-slate-400">{{ t('siteAdmin.subSites.inactive') }}</span>
              </td>
              <td class="px-4 py-2.5 text-right font-mono tabular-nums">
                <RouterLink :to="`/sites/${p.id}/manage/settings?tab=endpoints`" class="text-slate-200 hover:text-white hover:underline">
                  {{ p.endpointCount }}
                </RouterLink>
              </td>
              <td class="px-4 py-2.5 text-right font-mono tabular-nums">
                <RouterLink :to="`/sites/${p.id}/manage/members`" class="text-slate-200 hover:text-white hover:underline">
                  {{ p.memberCount }}
                </RouterLink>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5">
                <span class="flex items-center gap-3">
                  <RouterLink v-if="p.vncEnabled" :to="`/sites/${p.id}/manage/vnc-targets`" class="text-emerald-300 hover:underline">
                    {{ t('siteAdmin.subSites.vncEdgePoints') }}
                  </RouterLink>
                  <RouterLink v-if="p.webviewEnabled" :to="`/sites/${p.id}/manage/webview`" class="text-sky-300 hover:underline">
                    {{ t('siteAdmin.subSites.webviewAndHistory') }}
                  </RouterLink>
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 text-right">
                <div class="wd-actions">
                  <RouterLink :to="`/sites/${p.id}/overview`" :title="t('siteAdmin.subSites.openLiveView')" class="wd-act">
                    <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
                    {{ t('siteAdmin.subSites.liveView') }}
                  </RouterLink>
                  <RouterLink :to="`/sites/${p.id}/manage/settings`" class="wd-act">
                    {{ t('siteAdmin.subSites.manage') }}
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <SubSiteCreateModal
      :open="showCreateModal"
      :site="site"
      :on-created="handleCreated"
      @close="showCreateModal = false"
    />
  </div>
</template>
