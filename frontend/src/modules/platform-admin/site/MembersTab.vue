<script setup lang="ts">
import { computed, onActivated, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { SiteMember, SiteRole, User } from '../../../types/iam'
import { formatDateTime } from '../../../utils/format'
import { usePagination } from '../../../composables/usePagination'
import ConfirmActionModal from '../../../components/ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import ListRow from '../../../components/ListRow.vue'
import TablePagination from '../../../components/TablePagination.vue'

const props = defineProps<{
  siteId: string
}>()

const { t, te } = useI18n()
const toast = useToastStore()

const SITE_ROLE_OPTIONS: SelectOption<SiteRole>[] = [
  { value: 'SITE_MEMBER', label: 'SITE_MEMBER' },
  { value: 'SITE_OPERATOR', label: 'SITE_OPERATOR' },
]

const membersLoaded = ref(false)
const loadingMembers = ref(false)
const siteMembers = ref<SiteMember[]>([])
const siteMembersPag = usePagination(siteMembers)
const users = ref<User[]>([])
const assignUserId = ref('')
const assignRole = ref<SiteRole>('SITE_MEMBER')
const savingMember = ref(false)
const memberToRemove = ref<SiteMember | null>(null)

const userSelectOptions = computed<SelectOption<string>[]>(() =>
  users.value.filter((u) => !u.isPlatformAdmin).map((u) => ({ value: u.id, label: u.email })),
)

function formatAccountStatus(status: string): string {
  const key = `common.status.${status}`
  return te(key) ? t(key) : status
}

async function loadMembersAndUsers() {
  loadingMembers.value = true
  try {
    const [mRes, uRes] = await Promise.all([
      apiRequest<{ members: SiteMember[] }>(`/api/v1/iam/admin/sites/${props.siteId}/members`),
      apiRequest<{ users: User[] }>('/api/v1/iam/admin/users'),
    ])
    siteMembers.value = mRes.members || []
    users.value = uRes.users || []
    membersLoaded.value = true
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.loadMembersFailed'))
  } finally {
    loadingMembers.value = false
  }
}

async function addOrUpdateMember() {
  if (savingMember.value) return
  if (!assignUserId.value) {
    toast.error(t('platformAdmin.subSiteDetail.toast.selectUserRequired'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingMember.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/members/${assignUserId.value}`, {
      method: 'PUT',
      body: JSON.stringify({ role: assignRole.value }),
    })
    toast.success(t('platformAdmin.siteDetail.toast.memberRoleUpdated'))
    await loadMembersAndUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberAssignFailed'))
  } finally {
    savingMember.value = false
  }
}

async function confirmRemoveMember() {
  const m = memberToRemove.value
  memberToRemove.value = null
  if (!m) return
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/members/${m.userId}`, {
      method: 'DELETE',
    })
    toast.success(t('platformAdmin.subSiteDetail.toast.memberRemoved'))
    await loadMembersAndUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberRemoveFailed'))
  }
}

onActivated(() => {
  if (!membersLoaded.value) void loadMembersAndUsers()
})
</script>

<template>
  <div class="space-y-5">
    <section class="wd-panel p-4 sm:p-5">
      <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignTitle') }}</h2>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('platformAdmin.siteDetail.members.assignDesc') }}
      </p>
      <form class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center" @submit.prevent="addOrUpdateMember">
        <CustomSelect
          v-model="assignUserId"
          :options="userSelectOptions"
          :placeholder="t('platformAdmin.subSiteDetail.members.selectUserPlaceholder')"
          :aria-label="t('platformAdmin.subSiteDetail.members.selectUserAria')"
          class="w-full min-w-0 sm:flex-1"
          trigger-class="h-10"
        />
        <div class="flex items-center gap-2">
          <CustomSelect
            v-model="assignRole"
            :options="SITE_ROLE_OPTIONS"
            :aria-label="t('platformAdmin.siteDetail.members.siteRoleAria')"
            class="flex-1 sm:w-44 sm:flex-initial"
            trigger-class="h-10"
          />
          <button
            type="submit"
            :disabled="savingMember"
            class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
          >
            {{ t('platformAdmin.subSiteDetail.members.assignBtn') }}
          </button>
        </div>
      </form>
    </section>

    <section class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignedTitle') }}</h2>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">
          {{ t('platformAdmin.sites.totalCount', { count: siteMembers.length }) }}
        </span>
      </div>

      <div v-if="loadingMembers && !membersLoaded" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 2" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-44 rounded bg-slate-800" />
            <div class="h-3 w-24 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-16 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <div v-else-if="siteMembers.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.members.empty') }}
      </div>

      <div v-else>
        <!-- Mobile & Tablet Cards (< lg) -->
        <div class="wd-rows lg:hidden">
          <ListRow v-for="m in siteMembersPag.paginatedItems.value" :key="m.userId" :title="m.email">
            <template #meta>
              <span :class="{ 'text-indigo-300': m.role === 'SITE_OPERATOR' }">{{ m.role }}</span>
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('platformAdmin.subSiteDetail.members.colRole') }}</dt>
                <dd class="font-mono text-xs">{{ m.role }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.subSiteDetail.members.colAccountStatus') }}</dt>
                <dd>{{ formatAccountStatus(m.status) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.subSiteDetail.members.colAssigned') }}</dt>
                <dd class="tabular-nums">{{ formatDateTime(m.createdAt) }}</dd>
              </div>
            </dl>
            <template #actions>
              <button type="button" class="wd-sheet-btn wd-sheet-btn-danger" @click="memberToRemove = m">
                <Trash2 class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.sites.createSiteModal.remove') }}
              </button>
            </template>
          </ListRow>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.subSiteDetail.members.colEmail') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.subSiteDetail.members.colRole') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.subSiteDetail.members.colAccountStatus') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.subSiteDetail.members.colAssigned') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="m in siteMembersPag.paginatedItems.value" :key="m.userId">
                <td class="max-w-[260px] px-4 py-2.5 font-mono text-slate-100">
                  <span class="block truncate" :title="m.email">{{ m.email }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5">
                  <span
                    class="inline-flex font-mono text-xs"
                    :class="
                      m.role === 'SITE_OPERATOR'
                        ? 'text-indigo-300'
                        : 'text-slate-300'
                    "
                  >
                    {{ m.role }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-400">{{ formatAccountStatus(m.status) }}</td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                  {{ formatDateTime(m.createdAt) }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right">
                  <div class="wd-actions">
                    <button
                      type="button"
                      class="wd-act wd-act-danger"
                      @click="memberToRemove = m"
                    >
                      {{ t('platformAdmin.sites.createSiteModal.remove') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <TablePagination
        v-model:page="siteMembersPag.page.value"
        v-model:page-size="siteMembersPag.pageSize.value"
        :total-items="siteMembersPag.totalItems.value"
      />
    </section>

    <ConfirmActionModal
      :open="Boolean(memberToRemove)"
      :title="t('siteAdmin.members.removeModal.removeTitle')"
      :item-name="memberToRemove?.email"
      :description="t('siteAdmin.members.removeModal.removeDesc')"
      :confirm-label="t('siteAdmin.members.remove')"
      tone="danger"
      @close="memberToRemove = null"
      @confirm="confirmRemoveMember"
    />
  </div>
</template>
