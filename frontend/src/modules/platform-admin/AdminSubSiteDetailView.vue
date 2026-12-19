<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  ArrowLeft,
  ExternalLink,
  Layers,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Users,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useSiteStore } from '../../stores/sites'
import { formatDateTime } from '../../utils/format'
import { validateOptionalText, validateRequiredText } from '../../utils/validation'
import type { PortalDetail, User } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import TablePagination from '../../components/TablePagination.vue'
import SubSiteServicesList from '../../components/subsite/SubSiteServicesList.vue'
import SubSiteEndpointsPanel from '../../components/subsite/SubSiteEndpointsPanel.vue'
import SubSiteLifecyclePanel from '../../components/subsite/SubSiteLifecyclePanel.vue'
import { usePagination } from '../../composables/usePagination'

const { t, te } = useI18n()

type SubSiteTab = 'services' | 'endpoints' | 'members' | 'settings'

const tabs = computed<{ id: SubSiteTab; label: string; icon: typeof Layers }[]>(() => [
  { id: 'services', label: t('platformAdmin.subSiteDetail.tabs.services'), icon: Layers },
  { id: 'endpoints', label: t('platformAdmin.subSiteDetail.tabs.endpoints'), icon: ShieldCheck },
  { id: 'members', label: t('platformAdmin.subSiteDetail.tabs.members'), icon: Users },
  { id: 'settings', label: t('platformAdmin.subSiteDetail.tabs.settings'), icon: Settings },
])

function formatAccountStatus(status: string): string {
  const key = `common.status.${status}`
  return te(key) ? t(key) : status
}

const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()

const siteId = computed(() => String(route.params.siteId || ''))
const portalId = computed(() => String(route.params.portalId || ''))

function parseTab(val: unknown): SubSiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'endpoints' || s === 'members' || s === 'settings') return s
  return 'services'
}

const activeTab = ref<SubSiteTab>(parseTab(route.query.tab))

function setTab(tab: SubSiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
  if (tab === 'members' && !usersLoaded.value) {
    void loadUsers()
  }
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) {
      activeTab.value = next
      if (next === 'members' && !usersLoaded.value) {
        void loadUsers()
      }
    }
  },
)

const portal = ref<PortalDetail | null>(null)
const loading = ref(true)
const loadError = ref<string | null>(null)

// Members state
const users = ref<User[]>([])
const usersLoaded = ref(false)
const assignUserEmail = ref('')
const savingMember = ref(false)

// Settings state
const editName = ref('')
const editDescription = ref('')
const editSubmitted = ref(false)
const editTouched = ref(false)
const savingSettings = ref(false)

const membersList = computed(() => portal.value?.members ?? [])
const membersPag = usePagination(membersList)

const headerTitle = computed(() => {
  if (!portal.value) return t('platformAdmin.subSiteDetail.defaultTitle')
  return portal.value.parentSiteName
    ? `${portal.value.parentSiteName} / ${portal.value.name}`
    : portal.value.name
})

const assignedEmailsSet = computed(() => {
  const set = new Set<string>()
  for (const m of membersList.value) set.add(m.email.toLowerCase())
  return set
})

const userSelectOptions = computed<SelectOption<string>[]>(() =>
  users.value
    .filter((u) => !u.isPlatformAdmin && !assignedEmailsSet.value.has(u.email.toLowerCase()))
    .map((u) => ({ value: u.email, label: u.email })),
)

const editNameErr = computed(() =>
  editSubmitted.value || editTouched.value
    ? validateRequiredText(editName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
    : null,
)
const editDescErr = computed(() =>
  editSubmitted.value || editTouched.value
    ? validateOptionalText(editDescription.value, t('platformAdmin.sites.validation.descriptionField'), 500)
    : null,
)

async function loadPortal() {
  if (!siteId.value || !portalId.value) return
  loading.value = true
  loadError.value = null
  try {
    const res = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
    )
    portal.value = res
    if (!editTouched.value) {
      editName.value = res.name
      editDescription.value = res.description || ''
    }
    if (activeTab.value === 'members' && !usersLoaded.value) {
      void loadUsers()
    }
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('platformAdmin.subSiteDetail.toast.loadFailed')
    toast.error(err, t('platformAdmin.subSiteDetail.toast.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadUsers() {
  try {
    const res = await apiRequest<{ users: User[] }>('/api/v1/iam/admin/users')
    users.value = res.users || []
    usersLoaded.value = true
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.loadUsersFailed'))
  }
}

async function assignExistingUser() {
  if (!portal.value || savingMember.value) return
  if (!assignUserEmail.value) {
    toast.error(t('platformAdmin.subSiteDetail.toast.selectUserRequired'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingMember.value = true
  try {
    await apiRequest(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}/members/invite`,
      {
        method: 'POST',
        body: JSON.stringify({ email: assignUserEmail.value }),
      },
    )
    assignUserEmail.value = ''
    toast.success(t('platformAdmin.subSiteDetail.toast.memberAssigned'))
    await loadPortal()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberAssignFailed'))
  } finally {
    savingMember.value = false
  }
}

async function removeMember(userId: string) {
  try {
    await apiRequest(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}/members/${userId}`,
      { method: 'DELETE' },
    )
    toast.success(t('platformAdmin.subSiteDetail.toast.memberRemoved'))
    await loadPortal()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberRemoveFailed'))
  }
}

async function saveGeneralSettings() {
  if (!portal.value || savingSettings.value) return
  editSubmitted.value = true
  const nErr = validateRequiredText(editName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(editDescription.value, t('platformAdmin.sites.validation.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingSettings.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: editName.value.trim(),
          description: editDescription.value.trim(),
        }),
      },
    )
    portal.value = updated
    editName.value = updated.name
    editDescription.value = updated.description || ''
    editTouched.value = false
    toast.success(t('platformAdmin.subSiteDetail.toast.settingsSaved', { name: updated.name }))
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.settingsSaveFailed'))
  } finally {
    savingSettings.value = false
  }
}

function handlePortalUpdated(updated: PortalDetail) {
  portal.value = updated
}

async function handlePortalDeleted() {
  await router.push(`/admin/sites/${siteId.value}?tab=sub-sites`)
}

watch([siteId, portalId], () => {
  portal.value = null
  editTouched.value = false
  editSubmitted.value = false
  void loadPortal()
})

onMounted(() => {
  void loadPortal()
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top navigation & action bar -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div class="min-w-0 space-y-1.5">
        <div class="flex flex-wrap items-center gap-2 text-xs text-slate-400">
          <RouterLink
            to="/admin/sites"
            class="inline-flex items-center gap-1 text-slate-400 transition hover:text-white"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            {{ t('platformAdmin.sites.title') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <RouterLink
            :to="`/admin/sites/${siteId}?tab=sub-sites`"
            class="truncate text-slate-300 transition hover:text-white"
          >
            {{ portal?.parentSiteName || t('platformAdmin.subSiteDetail.parentSiteFallback') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <span class="truncate font-mono text-slate-300">{{ portal?.slug || portalId }}</span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{ headerTitle }}
          </h1>
          <StatusBadge v-if="portal" :status="portal.status" size="sm" />
          <span
            v-if="portal"
            class="hidden rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300 sm:inline-flex"
          >
            {{ portal.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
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

      <div v-if="portal" class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink
          :to="`/sites/${portal.id}/manage/settings`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
        >
          <SlidersHorizontal class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.subSiteDetail.manageSite') }}
        </RouterLink>
        <RouterLink
          :to="`/sites/${portal.id}/overview`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
        >
          <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.subSiteDetail.operatorView') }}
        </RouterLink>
      </div>
    </div>

    <!-- Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" :aria-label="t('platformAdmin.subSiteDetail.tabsAria')" class="flex min-w-max items-center gap-1">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          class="inline-flex min-h-11 items-center gap-1.5 border-b-2 px-3.5 py-2.5 text-xs font-medium transition sm:min-h-10"
          :class="
            activeTab === tab.id
              ? 'border-indigo-400 text-white'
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
      <div class="h-24 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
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
          <p class="font-semibold text-rose-100">{{ t('platformAdmin.subSiteDetail.unableToLoad') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadPortal"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="portal">
      <!-- Services tab -->
      <div v-if="activeTab === 'services'" class="space-y-4">
        <SubSiteServicesList
          :portal="portal"
          :parent-site-id="siteId"
          api-scope="admin"
          :item-title="headerTitle"
          :on-updated="handlePortalUpdated"
        />
      </div>

      <!-- VPN Endpoints tab -->
      <div v-else-if="activeTab === 'endpoints'">
        <SubSiteEndpointsPanel
          :portal="portal"
          :parent-site-id="siteId"
          api-scope="admin"
          accent="indigo"
          :on-updated="handlePortalUpdated"
        >
          <template #empty-peers-action>
            <RouterLink
              :to="`/admin/sites/${siteId}?tab=wireguard`"
              class="mt-2 inline-flex items-center gap-1 font-medium text-indigo-300 hover:text-indigo-200 hover:underline"
            >
              {{ t('platformAdmin.subSiteDetail.endpoints.createOnParent') }}
            </RouterLink>
          </template>
        </SubSiteEndpointsPanel>
      </div>

      <!-- Members tab -->
      <div v-else-if="activeTab === 'members'" class="space-y-5">
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.subSiteDetail.members.assignDesc') }}
          </p>
          <form class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center" @submit.prevent="assignExistingUser">
            <CustomSelect
              v-model="assignUserEmail"
              :options="userSelectOptions"
              :placeholder="t('platformAdmin.subSiteDetail.members.selectUserPlaceholder')"
              :aria-label="t('platformAdmin.subSiteDetail.members.selectUserAria')"
              class="w-full min-w-0 sm:flex-1"
              trigger-class="h-10"
            />
            <button
              type="submit"
              :disabled="savingMember"
              class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
            >
              {{ t('platformAdmin.subSiteDetail.members.assignBtn') }}
            </button>
          </form>
        </section>

        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignedTitle') }}</h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.sites.totalCount', { count: membersList.length }) }}
            </span>
          </div>

          <div v-if="membersList.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
            {{ t('platformAdmin.subSiteDetail.members.noMembers') }}
          </div>

          <div v-else>
            <div class="divide-y divide-slate-800/70 lg:hidden">
              <div
                v-for="m in membersPag.paginatedItems.value"
                :key="m.userId"
                class="flex items-center justify-between gap-3 p-3.5 text-xs"
              >
                <div class="min-w-0">
                  <p class="truncate font-mono text-slate-100">{{ m.email }}</p>
                  <div class="mt-1 flex items-center gap-1.5">
                    <span class="inline-flex rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-300">
                      SITE_MEMBER
                    </span>
                  </div>
                </div>
                <button
                  type="button"
                  class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 sm:h-8 sm:text-[11px]"
                  @click="removeMember(m.userId)"
                >
                  {{ t('platformAdmin.sites.createSiteModal.remove') }}
                </button>
              </div>
            </div>

            <div class="hidden overflow-x-auto lg:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.subSiteDetail.members.colEmail') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.members.colRole') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.members.colAccountStatus') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.subSiteDetail.members.colAssigned') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="m in membersPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
                    <td class="max-w-[260px] px-4 py-2.5 font-mono text-slate-100 sm:px-5">
                      <span class="block truncate" :title="m.email">{{ m.email }}</span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5">
                      <span class="inline-flex rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-300">
                        SITE_MEMBER
                      </span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-400">{{ formatAccountStatus(m.status) }}</td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                      {{ formatDateTime(m.createdAt) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                      <button
                        type="button"
                        class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline"
                        @click="removeMember(m.userId)"
                      >
                        {{ t('platformAdmin.sites.createSiteModal.remove') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <TablePagination
            v-model:page="membersPag.page.value"
            v-model:page-size="membersPag.pageSize.value"
            :total-items="membersPag.totalItems.value"
          />
        </section>
      </div>

      <!-- Settings and lifecycle tab -->
      <div v-else-if="activeTab === 'settings'" class="space-y-5">
        <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.settings.generalTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.subSiteDetail.settings.generalDesc') }}
            </p>
          </div>

          <form novalidate class="space-y-3" @submit.prevent="saveGeneralSettings">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label for="subsite-edit-name" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.sites.createSubSiteModal.subSiteName') }}
                </label>
                <input
                  id="subsite-edit-name"
                  v-model="editName"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
              </div>
              <div>
                <label for="subsite-edit-desc" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.sites.createSubSiteModal.descriptionOptional') }}
                </label>
                <input
                  id="subsite-edit-desc"
                  v-model="editDescription"
                  :placeholder="t('platformAdmin.subSiteDetail.settings.descPlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="editDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editDescErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editDescErr }}</p>
              </div>
            </div>
            <div>
              <button
                type="submit"
                :disabled="savingSettings"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
              >
                {{ t('platformAdmin.subSiteDetail.settings.saveSettings') }}
              </button>
            </div>
          </form>

          <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-2 xl:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.subSiteId') }}</dt>
              <dd class="mt-1 break-all font-mono text-slate-200">{{ portal.id }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.slug') }}</dt>
              <dd class="mt-1 font-mono text-slate-200">{{ portal.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.parentSite') }}</dt>
              <dd class="mt-1">
                <RouterLink
                  :to="`/admin/sites/${portal.siteId}`"
                  class="font-medium text-indigo-300 hover:text-indigo-200 hover:underline"
                >
                  {{ portal.parentSiteName || portal.siteId }}
                </RouterLink>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.createdAt') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(portal.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <SubSiteLifecyclePanel
          :portal="portal"
          :parent-site-id="siteId"
          api-scope="admin"
          :item-title="headerTitle"
          :on-updated="handlePortalUpdated"
          :on-deleted="handlePortalDeleted"
        />
      </div>
    </template>
  </div>
</template>
