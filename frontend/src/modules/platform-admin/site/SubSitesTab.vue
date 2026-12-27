<script setup lang="ts">
import { onActivated, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ChevronRight, Plus } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { PortalDetail, PortalSummary, Site } from '../../../types/iam'
import { SITE_SERVICES } from '../../../utils/siteServices'
import { usePagination } from '../../../composables/usePagination'
import ListRow from '../../../components/ListRow.vue'
import LoadErrorBanner from '../../../components/LoadErrorBanner.vue'
import StatusBadge from '../../../components/StatusBadge.vue'
import TablePagination from '../../../components/TablePagination.vue'
import SubSiteCreateModal from '../../../components/subsite/SubSiteCreateModal.vue'

const props = defineProps<{
  site: Site
}>()

const { t } = useI18n()
const router = useRouter()
const toast = useToastStore()

const subSitesLoaded = ref(false)
const loadingSubSites = ref(false)
const subSitesError = ref<string | null>(null)
const subSites = ref<PortalSummary[]>([])
const subSitesPag = usePagination(subSites)
const showCreateSubSite = ref(false)

async function loadSubSites() {
  loadingSubSites.value = true
  subSitesError.value = null
  try {
    const res = await apiRequest<{ portals: PortalSummary[] }>(
      `/api/v1/iam/admin/sites/${props.site.id}/portals`,
    )
    subSites.value = res.portals || []
    subSitesLoaded.value = true
  } catch (err) {
    subSitesError.value = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadSubSitesFailed')
    toast.error(err, t('platformAdmin.siteDetail.toast.loadSubSitesFailed'))
  } finally {
    loadingSubSites.value = false
  }
}

async function openCreatedSubSite(created: PortalDetail) {
  showCreateSubSite.value = false
  await router.push(`/admin/sites/${created.siteId}/sub-sites/${created.id}?tab=endpoints`)
}

onActivated(() => {
  if (!subSitesLoaded.value) void loadSubSites()
})
</script>

<template>
  <div class="space-y-4">
    <section class="wd-list">
      <div class="wd-toolbar">
        <div>
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.sites.subSitesTitle') }}</h2>
            <span
              v-if="site.limits?.maxSubSites !== undefined"
              class="font-mono text-xs tabular-nums"
              :class="
                subSites.length >= site.limits.maxSubSites
                  ? 'text-amber-200'
                  : 'text-slate-300'
              "
            >
              {{ t('platformAdmin.siteDetail.subSites.limitBadge', { used: subSites.length, max: site.limits.maxSubSites }) }}
            </span>
          </div>
          <p class="mt-0.5 text-xs text-slate-400">
            {{
              site.limits?.maxSubSites === 0
                ? t('platformAdmin.siteDetail.subSites.disabledNotice')
                : t('platformAdmin.siteDetail.subSites.subtitle')
            }}
          </p>
        </div>
        <button
          type="button"
          :disabled="site.limits?.maxSubSites !== undefined && subSites.length >= site.limits.maxSubSites"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:cursor-not-allowed disabled:opacity-40 sm:h-9"
          @click="showCreateSubSite = true"
        >
          <Plus class="h-4 w-4" aria-hidden="true" />
          {{ t('platformAdmin.sites.createSubSite') }}
        </button>
      </div>

      <div v-if="loadingSubSites && !subSitesLoaded" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 2" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-40 rounded bg-slate-800" />
            <div class="h-3 w-32 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <LoadErrorBanner v-else-if="subSitesError && subSites.length === 0" :message="subSitesError" class="m-4" @retry="loadSubSites" />

      <div v-else-if="subSites.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.subSites.empty') }}
      </div>

      <div v-else>
        <!-- Mobile & Tablet Cards (< xl so 6-col table stays spacious) -->
        <div class="wd-rows xl:hidden">
          <ListRow v-for="p in subSitesPag.paginatedItems.value" :key="p.id" :title="p.name" :to="`/admin/sites/${site.id}/sub-sites/${p.id}`">
            <template #meta>
              <template v-for="svc in SITE_SERVICES" :key="svc.key">
                <span v-if="p[svc.key]" class="shrink-0" :class="svc.textClass">{{ svc.name }}</span>
              </template>
              <span class="truncate tabular-nums">
                {{ t('platformAdmin.siteDetail.subSites.summaryCounts', { endpoints: p.endpointCount, members: p.memberCount }) }}
              </span>
            </template>
            <template #aside>
              <StatusBadge :status="p.status" class="shrink-0" />
            </template>
          </ListRow>
        </div>

        <!-- Desktop Table (xl+) -->
        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.subSites.colSubSite') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.tabs.services') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.subSiteDetail.tabs.endpoints') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.tabs.members') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="p in subSitesPag.paginatedItems.value" :key="p.id">
                <td class="max-w-[240px] px-4 py-2.5">
                  <RouterLink
                    :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                    class="block truncate font-medium text-white transition hover:text-indigo-300"
                    :title="p.name"
                  >
                    {{ p.name }}
                  </RouterLink>
                  <p class="truncate font-mono text-[11px] text-slate-500">{{ p.slug }}</p>
                </td>
                <td class="space-y-0.5 whitespace-nowrap px-4 py-2.5">
                  <StatusBadge :status="p.status" />
                  <p class="text-[11px] text-slate-500">
                    {{ p.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
                  </p>
                </td>
                <td class="px-4 py-2.5 text-[11px]">
                  <div class="flex flex-wrap gap-1.5">
                    <template v-for="svc in SITE_SERVICES" :key="svc.key">
                      <span v-if="p[svc.key]" class="text-xs" :class="svc.textClass">
                        {{ svc.name }}
                      </span>
                    </template>
                    <span v-if="!SITE_SERVICES.some((svc) => p[svc.key])" class="text-slate-500">
                      {{ t('platformAdmin.sites.none') }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                  {{ p.endpointCount }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                  {{ p.memberCount }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right">
                  <div class="wd-actions">
                    <RouterLink
                      :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                      class="wd-act"
                    >
                      {{ t('platformAdmin.sites.manage') }}
                      <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                    </RouterLink>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <TablePagination
        v-model:page="subSitesPag.page.value"
        v-model:page-size="subSitesPag.pageSize.value"
        :total-items="subSitesPag.totalItems.value"
      />
    </section>

    <SubSiteCreateModal
      :open="showCreateSubSite"
      api-scope="admin"
      :site="site"
      :on-created="openCreatedSubSite"
      @close="showCreateSubSite = false"
    />
  </div>
</template>
