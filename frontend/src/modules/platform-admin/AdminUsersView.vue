<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { Mail, Plus, ShieldCheck, Trash2, X } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useToastStore } from '../../stores/toast'
import { validateEmail } from '../../utils/validation'
import type { Site, SiteRole, User } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

interface DraftSiteMembership {
  siteId: string
  siteName: string
  role: SiteRole
}

const SITE_ROLE_OPTIONS: SelectOption<SiteRole>[] = [
  { value: 'SITE_MEMBER', label: 'Site Member' },
  { value: 'SITE_OPERATOR', label: 'Site Operator' },
]

const auth = useAuthStore()
const toast = useToastStore()
const users = ref<User[]>([])
const sites = ref<Site[]>([])
const usersPag = usePagination(users)
const userToDelete = ref<User | null>(null)
const resendingId = ref<string | null>(null)

const showInvite = ref(false)
const inviteEmail = ref('')
const inviteAdmin = ref(false)
const inviteMemberships = ref<DraftSiteMembership[]>([])
const draftSiteId = ref('')
const draftRole = ref<SiteRole>('SITE_MEMBER')
const inviteSubmitted = ref(false)
const inviteTouched = ref(false)
const inviting = ref(false)

const inviteEmailErr = computed(() =>
  inviteSubmitted.value || inviteTouched.value ? validateEmail(inviteEmail.value, 'User email') : null,
)

const availableSiteOptions = computed<SelectOption<string>[]>(() => {
  const chosen = new Set(inviteMemberships.value.map((m) => m.siteId))
  return sites.value
    .filter((s) => !chosen.has(s.id))
    .map((s) => ({ value: s.id, label: s.name }))
})

function openInviteModal() {
  inviteEmail.value = ''
  inviteAdmin.value = false
  inviteMemberships.value = []
  draftSiteId.value = ''
  draftRole.value = 'SITE_MEMBER'
  inviteSubmitted.value = false
  inviteTouched.value = false
  showInvite.value = true
  if (sites.value.length === 0) {
    void loadSites()
  }
}

function addDraftMembership() {
  if (!draftSiteId.value) return
  if (inviteMemberships.value.some((m) => m.siteId === draftSiteId.value)) return
  const site = sites.value.find((s) => s.id === draftSiteId.value)
  if (!site) return
  inviteMemberships.value.push({
    siteId: site.id,
    siteName: site.name,
    role: draftRole.value,
  })
  draftSiteId.value = ''
  draftRole.value = 'SITE_MEMBER'
}

function removeDraftMembership(siteId: string) {
  inviteMemberships.value = inviteMemberships.value.filter((m) => m.siteId !== siteId)
}

async function loadUsers() {
  try {
    const res = await apiRequest<{ users: User[] }>('/api/v1/iam/admin/users')
    users.value = res.users || []
  } catch (err) {
    toast.error(err, 'Failed to load users')
  }
}

async function loadSites() {
  try {
    const res = await apiRequest<{ sites: Site[] }>('/api/v1/iam/admin/sites')
    sites.value = res.sites || []
  } catch (err) {
    toast.error(err, 'Failed to load sites')
  }
}

// Let open CustomSelect menus consume Escape before dismissing the invite modal.
function onKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !showInvite.value) return
  if (document.querySelector('[role="listbox"]')) return
  showInvite.value = false
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  void Promise.all([loadUsers(), loadSites()])
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

async function createInvite() {
  inviteSubmitted.value = true
  const emailErr = validateEmail(inviteEmail.value, 'User email')
  if (emailErr) {
    toast.error(emailErr, 'Validation Error')
    return
  }
  inviting.value = true
  try {
    const payload: {
      email: string
      isPlatformAdmin: boolean
      memberships?: { siteId: string; role: SiteRole }[]
    } = {
      email: inviteEmail.value.trim(),
      isPlatformAdmin: inviteAdmin.value,
    }
    // Platform admins automatically get full site access, so explicit memberships only apply to standard users.
    if (!inviteAdmin.value && inviteMemberships.value.length > 0) {
      payload.memberships = inviteMemberships.value.map((m) => ({
        siteId: m.siteId,
        role: m.role,
      }))
    }
    const res = await apiRequest<{ user: User; inviteSent: boolean }>('/api/v1/iam/admin/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    showInvite.value = false
    inviteEmail.value = ''
    inviteAdmin.value = false
    inviteMemberships.value = []
    if (res.inviteSent) {
      toast.success(`Invite email dispatched to ${res.user.email}.`)
    } else {
      toast.warning(
        `User ${res.user.email} created, but MailGopher failed to queue email. Use Resend Invite once SMTP is ready.`,
        'Invite Email Pending',
      )
    }
    await loadUsers()
  } catch (err) {
    toast.error(err, 'Failed to invite user')
  } finally {
    inviting.value = false
  }
}

async function resendInvite(u: User) {
  resendingId.value = u.id
  try {
    const res = await apiRequest<{ inviteSent: boolean }>(`/api/v1/iam/admin/users/${u.id}/resend-invite`, {
      method: 'POST',
    })
    if (res.inviteSent) {
      toast.success(`Re-sent invite email to ${u.email}.`)
    } else {
      toast.warning(`Failed to queue invite email to ${u.email}.`)
    }
  } catch (err) {
    toast.error(err, 'Failed to resend invite')
    // A 409 indicates the invitation was already accepted or purged; refresh so the table catches up.
    if (err instanceof ApiError && err.status === 409) {
      await loadUsers()
    }
  } finally {
    resendingId.value = null
  }
}

async function toggleDisabled(u: User) {
  const nextStatus = u.status === 'DISABLED' ? 'ACTIVE' : 'DISABLED'
  try {
    await apiRequest(`/api/v1/iam/admin/users/${u.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ status: nextStatus }),
    })
    toast.success(`${nextStatus === 'ACTIVE' ? 'Enabled' : 'Disabled'} ${u.email}.`)
    await loadUsers()
  } catch (err) {
    toast.error(err, 'Failed to update user status')
  }
}

function deleteUser(u: User) {
  userToDelete.value = u
}

// Deleting an INVITED user revokes the pending invitation; deleting an active/disabled user removes the account.
async function confirmDeleteUser() {
  const u = userToDelete.value
  userToDelete.value = null
  if (!u) return
  try {
    await apiRequest(`/api/v1/iam/admin/users/${u.id}`, { method: 'DELETE' })
    toast.success(u.status === 'INVITED' ? `Revoked invitation for ${u.email}.` : `Deleted user ${u.email}.`)
    await loadUsers()
  } catch (err) {
    toast.error(err, u.status === 'INVITED' ? 'Failed to revoke invitation' : 'Failed to delete user')
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">Users & Email Invites</h1>
        <p class="mt-0.5 text-xs text-slate-400">Create users via single-use 48-hour email invitations dispatched by MailGopher. Unregistered invitations are automatically removed after 168 hours without a resend.</p>
      </div>
      <button
        type="button"
        class="inline-flex h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:w-auto"
        @click="openInviteModal"
      >
        <Plus class="h-4 w-4" />
        Invite User
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="u in usersPag.paginatedItems.value" :key="u.id" class="space-y-3 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <p class="break-all font-mono text-sm font-medium text-white">{{ u.email }}</p>
              <p class="mt-0.5 text-slate-400">{{ u.isPlatformAdmin ? 'Platform Admin' : 'Standard User' }}</p>
            </div>
            <StatusBadge :status="u.status" size="sm" />
          </div>

          <div class="space-y-1.5">
            <p class="text-[11px] font-medium text-slate-400">Accessible Sites</p>
            <span
              v-if="u.isPlatformAdmin"
              class="inline-flex items-center gap-1 rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300"
            >
              <ShieldCheck class="h-3 w-3" /> All sites (Platform Admin)
            </span>
            <div v-else-if="u.memberships && u.memberships.length > 0" class="flex flex-wrap gap-1.5">
              <RouterLink
                v-for="m in u.memberships"
                :key="m.siteId"
                :to="{ path: `/admin/sites/${m.siteId}`, query: { tab: 'members' } }"
                class="inline-flex items-center gap-1.5 rounded-md border border-slate-700/80 bg-slate-950/70 px-2 py-0.5 text-[11px] text-slate-200 transition hover:border-indigo-500/50 hover:text-white"
              >
                <span class="truncate">{{ m.siteName }}</span>
                <span
                  class="rounded px-1 py-0.5 font-mono text-[10px]"
                  :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
                >
                  {{ m.role }}
                </span>
              </RouterLink>
            </div>
            <span v-else class="text-slate-500">No sites assigned</span>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              v-if="u.status === 'INVITED'"
              type="button"
              :disabled="resendingId === u.id"
              class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 text-[11px] font-medium text-amber-200 hover:bg-amber-500/20 disabled:opacity-50"
              @click="resendInvite(u)"
            >
              <Mail class="h-3.5 w-3.5" /> Resend Invite
            </button>
            <button
              v-if="u.status !== 'INVITED'"
              type="button"
              class="inline-flex h-8 flex-1 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
              @click="toggleDisabled(u)"
            >
              {{ u.status === 'DISABLED' ? 'Enable Account' : 'Disable Account' }}
            </button>
            <button
              type="button"
              :disabled="u.id === auth.user?.id"
              :title="
                u.id === auth.user?.id
                  ? 'Platform Administrators cannot delete their own profile'
                  : u.status === 'INVITED'
                    ? 'Revoke and delete invitation'
                    : 'Delete user'
              "
              :aria-label="u.status === 'INVITED' ? 'Revoke invitation' : 'Delete user'"
              class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-35"
              @click="deleteUser(u)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
        <div v-if="users.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">No users found.</div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-3">Email</th>
              <th class="px-4 py-3">Status</th>
              <th class="px-4 py-3">Role</th>
              <th class="px-4 py-3">Accessible Sites</th>
              <th class="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="u in usersPag.paginatedItems.value" :key="u.id" class="hover:bg-slate-800/30">
              <td class="px-4 py-3 font-mono text-slate-200">{{ u.email }}</td>
              <td class="px-4 py-3"><StatusBadge :status="u.status" size="sm" /></td>
              <td class="whitespace-nowrap px-4 py-3 text-slate-300">{{ u.isPlatformAdmin ? 'Platform Admin' : 'Standard User' }}</td>
              <td class="px-4 py-3">
                <span
                  v-if="u.isPlatformAdmin"
                  class="inline-flex items-center gap-1 rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300"
                >
                  <ShieldCheck class="h-3 w-3" /> All sites (Platform Admin)
                </span>
                <div v-else-if="u.memberships && u.memberships.length > 0" class="flex flex-wrap gap-1.5">
                  <RouterLink
                    v-for="m in u.memberships"
                    :key="m.siteId"
                    :to="{ path: `/admin/sites/${m.siteId}`, query: { tab: 'members' } }"
                    class="inline-flex items-center gap-1.5 rounded-md border border-slate-700/80 bg-slate-950/70 px-2 py-0.5 text-[11px] text-slate-200 transition hover:border-indigo-500/50 hover:text-white"
                  >
                    <span>{{ m.siteName }}</span>
                    <span
                      class="rounded px-1 py-0.5 font-mono text-[10px]"
                      :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
                    >
                      {{ m.role }}
                    </span>
                  </RouterLink>
                </div>
                <span v-else class="text-slate-500">No sites assigned</span>
              </td>
              <td class="px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    v-if="u.status === 'INVITED'"
                    type="button"
                    :disabled="resendingId === u.id"
                    class="inline-flex items-center gap-1 rounded border border-amber-500/40 bg-amber-500/10 px-2 py-1 text-[11px] text-amber-200 transition hover:bg-amber-500/20 disabled:opacity-50"
                    @click="resendInvite(u)"
                  >
                    <Mail class="h-3 w-3" /> Resend Invite
                  </button>
                  <button
                    v-if="u.status !== 'INVITED'"
                    type="button"
                    class="rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    @click="toggleDisabled(u)"
                  >
                    {{ u.status === 'DISABLED' ? 'Enable' : 'Disable' }}
                  </button>
                  <button
                    type="button"
                    :disabled="u.id === auth.user?.id"
                    class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-35"
                    :title="
                      u.id === auth.user?.id
                        ? 'Platform Administrators cannot delete their own profile'
                        : u.status === 'INVITED'
                          ? 'Revoke and delete invitation'
                          : 'Delete user'
                    "
                    :aria-label="u.status === 'INVITED' ? 'Revoke invitation' : 'Delete user'"
                    @click="deleteUser(u)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="users.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">No users found.</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="usersPag.page.value"
        v-model:page-size="usersPag.pageSize.value"
        :total-items="usersPag.totalItems.value"
      />
    </div>

    <Teleport to="body">
      <div
        v-if="showInvite"
        role="dialog"
        aria-modal="true"
        aria-labelledby="invite-user-title"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="showInvite = false"
      >
        <div class="max-h-[90dvh] w-full max-w-lg overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6">
          <div class="flex items-center justify-between gap-2">
            <h2 id="invite-user-title" class="text-base font-semibold text-white">Invite New User</h2>
            <button
              type="button"
              aria-label="Close modal"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showInvite = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <form novalidate class="mt-4 space-y-4" @submit.prevent="createInvite">
            <div>
              <label class="mb-1 block text-xs text-slate-400">User Email</label>
              <input
                v-model="inviteEmail"
                type="email"
                placeholder="operator@example.com"
                class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-sm text-white focus:outline-none"
                :class="inviteEmailErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                @blur="inviteTouched = true"
              />
              <p v-if="inviteEmailErr" class="mt-1 text-[11px] text-rose-400">{{ inviteEmailErr }}</p>
            </div>

            <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200">
              <input v-model="inviteAdmin" type="checkbox" />
              Grant Platform Administrator privileges
            </label>

            <div
              v-if="inviteAdmin"
              class="rounded-xl border border-indigo-500/30 bg-indigo-500/10 px-3.5 py-2.5 text-xs text-indigo-200"
            >
              Platform Administrators automatically have operator access to all sites and are not assigned individual site roles.
            </div>

            <div v-else class="space-y-3 rounded-xl border border-slate-800 bg-slate-950/60 p-3.5">
              <div>
                <p class="text-xs font-medium text-slate-200">Initial Site Access (Optional)</p>
                <p class="mt-0.5 text-[11px] text-slate-400">
                  Leave empty to invite with zero site access, or pre-assign sites as Site Operator or Site Member.
                </p>
              </div>

              <div v-if="inviteMemberships.length > 0" class="space-y-2">
                <div
                  v-for="m in inviteMemberships"
                  :key="m.siteId"
                  class="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/90 px-2.5 py-1.5 text-xs"
                >
                  <span class="min-w-0 flex-1 truncate font-medium text-slate-100">{{ m.siteName }}</span>
                  <CustomSelect
                    v-model="m.role"
                    :options="SITE_ROLE_OPTIONS"
                    size="sm"
                    :aria-label="`Site role for ${m.siteName}`"
                    class="w-36 shrink-0"
                  />
                  <button
                    type="button"
                    :aria-label="`Remove ${m.siteName}`"
                    class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-slate-400 hover:bg-slate-800 hover:text-rose-300"
                    @click="removeDraftMembership(m.siteId)"
                  >
                    <X class="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              <div v-if="sites.length === 0" class="text-[11px] text-slate-500">
                No sites exist yet. You can assign site access later.
              </div>
              <div v-else-if="availableSiteOptions.length > 0" class="flex flex-col gap-2 sm:flex-row sm:items-center">
                <CustomSelect
                  v-model="draftSiteId"
                  :options="availableSiteOptions"
                  placeholder="Select site..."
                  aria-label="Select site to assign"
                  size="sm"
                  class="w-full min-w-0 sm:flex-1"
                />
                <div class="flex items-center gap-2">
                  <CustomSelect
                    v-model="draftRole"
                    :options="SITE_ROLE_OPTIONS"
                    aria-label="Select initial site role"
                    size="sm"
                    class="flex-1 sm:w-36 sm:flex-initial"
                  />
                  <button
                    type="button"
                    :disabled="!draftSiteId"
                    class="inline-flex h-8 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 disabled:cursor-not-allowed disabled:opacity-40"
                    @click="addDraftMembership"
                  >
                    <Plus class="h-3.5 w-3.5" /> Add
                  </button>
                </div>
              </div>
              <p v-else class="text-[11px] text-slate-500">All available sites have been added.</p>
            </div>

            <div class="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 hover:bg-slate-800"
                @click="showInvite = false"
              >
                Cancel
              </button>
              <button
                type="submit"
                :disabled="inviting"
                class="inline-flex h-9 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white hover:bg-indigo-400 disabled:opacity-50"
              >
                {{ inviting ? 'Sending Invite...' : 'Create & Send Invite' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>

    <DeleteConfirmModal
      :open="Boolean(userToDelete)"
      :title="userToDelete?.status === 'INVITED' ? 'Revoke Invitation' : 'Delete User'"
      :item-name="userToDelete?.email || ''"
      :description="
        userToDelete?.status === 'INVITED'
          ? 'This pending invitation, its activation link, and any assigned site memberships will be permanently deleted.'
          : 'This user account and all of its site memberships will be permanently removed.'
      "
      @close="userToDelete = null"
      @confirm="confirmDeleteUser"
    />
  </div>
</template>
