<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Mail, Plus, Share2, ShieldCheck, Trash2, X } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useToastStore } from '../../stores/toast'
import { validateEmail } from '../../utils/validation'
import type { Site, SiteRole, User, UserSiteMembership } from '../../types/iam'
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

const auth = useAuthStore()
const toast = useToastStore()
const { t } = useI18n()

const SITE_ROLE_OPTIONS = computed<SelectOption<SiteRole>[]>(() => [
  { value: 'SITE_MEMBER', label: t('platformAdmin.users.roleSiteMember') },
  { value: 'SITE_OPERATOR', label: t('platformAdmin.users.roleSiteOperator') },
])

const users = ref<User[]>([])
const sites = ref<Site[]>([])
const usersPag = usePagination(users)
const loading = ref(true)
const loadError = ref<string | null>(null)
const userToDelete = ref<User | null>(null)
const resendingId = ref<string | null>(null)

const showInvite = ref(false)
const inviteModalRef = ref<HTMLElement | null>(null)
const inviteEmailInput = ref<HTMLInputElement | null>(null)
let previouslyFocused: HTMLElement | null = null
const inviteEmail = ref('')
const inviteAdmin = ref(false)
const inviteMemberships = ref<DraftSiteMembership[]>([])
const draftSiteId = ref('')
const draftRole = ref<SiteRole>('SITE_MEMBER')
const inviteSubmitted = ref(false)
const inviteTouched = ref(false)
const inviting = ref(false)

const inviteEmailErr = computed(() =>
  inviteSubmitted.value || inviteTouched.value
    ? validateEmail(inviteEmail.value, t('platformAdmin.users.inviteModal.emailField'))
    : null,
)

const availableSiteOptions = computed<SelectOption<string>[]>(() => {
  const chosen = new Set(inviteMemberships.value.map((m) => m.siteId))
  return sites.value
    .filter((s) => !chosen.has(s.id))
    .map((s) => ({ value: s.id, label: s.name }))
})

function membershipRoute(m: UserSiteMembership) {
  if (m.scopeType === 'PORTAL' && m.parentSiteId) {
    return { path: `/admin/sites/${m.parentSiteId}/sub-sites/${m.siteId}`, query: { tab: 'members' } }
  }
  return { path: `/admin/sites/${m.siteId}`, query: { tab: 'members' } }
}

function membershipLabel(m: UserSiteMembership): string {
  if (m.scopeType === 'PORTAL' && m.parentSiteName) {
    return `${m.parentSiteName} / ${m.siteName}`
  }
  return m.siteName
}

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
  loading.value = true
  loadError.value = null
  try {
    const res = await apiRequest<{ users: User[] }>('/api/v1/iam/admin/users')
    users.value = res.users || []
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('platformAdmin.users.toasts.loadUsersFailed')
    toast.error(err, t('platformAdmin.users.toasts.loadUsersFailed'))
  } finally {
    loading.value = false
  }
}

async function loadSites() {
  try {
    const res = await apiRequest<{ sites: Site[] }>('/api/v1/iam/admin/sites')
    sites.value = res.sites || []
  } catch (err) {
    toast.error(err, t('platformAdmin.users.toasts.loadSitesFailed'))
  }
}

watch(showInvite, async (isOpen) => {
  if (isOpen) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    inviteEmailInput.value?.focus()
  } else if (previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

// Let open CustomSelect menus consume Escape before dismissing the invite modal; trap Tab focus inside dialog.
function onKeydown(e: KeyboardEvent) {
  if (!showInvite.value) return
  if (e.key === 'Escape') {
    if (document.querySelector('[role="listbox"]')) return
    showInvite.value = false
    return
  }
  if (e.key === 'Tab' && inviteModalRef.value) {
    const focusables = Array.from(
      inviteModalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    )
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

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  void Promise.all([loadUsers(), loadSites()])
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

async function createInvite() {
  inviteSubmitted.value = true
  const emailErr = validateEmail(inviteEmail.value, t('platformAdmin.users.inviteModal.emailField'))
  if (emailErr) {
    toast.error(emailErr, t('siteAdmin.members.validationErrorTitle'))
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
      toast.success(t('platformAdmin.users.toasts.inviteSent', { email: res.user.email }))
    } else {
      toast.warning(
        t('platformAdmin.users.toasts.inviteMailFailed', { email: res.user.email }),
        t('platformAdmin.users.toasts.invitePendingTitle'),
      )
    }
    await loadUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.users.toasts.inviteFailed'))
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
      toast.success(t('platformAdmin.users.toasts.resendSent', { email: u.email }))
    } else {
      toast.warning(t('platformAdmin.users.toasts.resendMailFailed', { email: u.email }))
    }
  } catch (err) {
    toast.error(err, t('platformAdmin.users.toasts.resendFailed'))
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
    toast.success(
      nextStatus === 'ACTIVE'
        ? t('platformAdmin.users.toasts.enabled', { email: u.email })
        : t('platformAdmin.users.toasts.disabled', { email: u.email }),
    )
    await loadUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.users.toasts.statusUpdateFailed'))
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
    toast.success(
      u.status === 'INVITED'
        ? t('platformAdmin.users.toasts.revoked', { email: u.email })
        : t('platformAdmin.users.toasts.deleted', { email: u.email }),
    )
    await loadUsers()
  } catch (err) {
    toast.error(
      err,
      u.status === 'INVITED'
        ? t('platformAdmin.users.toasts.revokeFailed')
        : t('platformAdmin.users.toasts.deleteFailed'),
    )
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ t('platformAdmin.users.title') }}
        </h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.users.subtitle') }}</p>
      </div>
      <button
        type="button"
        class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:h-9 sm:w-auto"
        @click="openInviteModal"
      >
        <Plus class="h-4 w-4" aria-hidden="true" />
        {{ t('platformAdmin.users.inviteButton') }}
      </button>
    </div>

    <div
      v-if="loadError && users.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <span>{{ loadError }}</span>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadUsers"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Loading Skeleton -->
      <div v-if="loading && users.length === 0" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 3" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-48 rounded bg-slate-800" />
            <div class="h-3 w-32 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile & Tablet Cards (< lg) -->
        <div class="divide-y divide-slate-800/70 lg:hidden">
          <div v-for="u in usersPag.paginatedItems.value" :key="u.id" class="space-y-3 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="break-all font-mono text-sm font-medium text-white">{{ u.email }}</p>
                <p class="mt-0.5 text-slate-400">
                  {{ u.isPlatformAdmin ? t('platformAdmin.users.rolePlatformAdmin') : t('platformAdmin.users.roleStandardUser') }}
                </p>
              </div>
              <StatusBadge :status="u.status" size="sm" />
            </div>

            <div class="space-y-1.5 border-t border-slate-800/70 pt-2.5">
              <p class="text-[11px] font-medium text-slate-400">{{ t('platformAdmin.users.accessibleSites') }}</p>
              <span
                v-if="u.isPlatformAdmin"
                class="inline-flex items-center gap-1 rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300"
              >
                <ShieldCheck class="h-3 w-3" aria-hidden="true" /> {{ t('platformAdmin.users.allSitesAdmin') }}
              </span>
              <div v-else-if="u.memberships && u.memberships.length > 0" class="flex flex-wrap gap-1.5">
                <RouterLink
                  v-for="m in u.memberships"
                  :key="`${m.scopeType || 'SITE'}-${m.siteId}`"
                  :to="membershipRoute(m)"
                  class="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-slate-700/80 bg-slate-950/70 px-2 py-1 text-[11px] text-slate-200 transition hover:border-indigo-500/50 hover:text-white"
                >
                  <Share2 v-if="m.scopeType === 'PORTAL'" class="h-3 w-3 shrink-0 text-indigo-400" aria-hidden="true" />
                  <span class="truncate">{{ membershipLabel(m) }}</span>
                  <span
                    class="rounded px-1 py-0.5 font-mono text-[10px]"
                    :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
                  >
                    {{ m.role }}
                  </span>
                </RouterLink>
              </div>
              <span v-else class="text-slate-500">{{ t('platformAdmin.users.noSitesAssigned') }}</span>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <button
                v-if="u.status === 'INVITED'"
                type="button"
                :disabled="resendingId === u.id"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 text-xs font-medium text-amber-200 transition hover:bg-amber-500/20 disabled:opacity-50 sm:h-9"
                @click="resendInvite(u)"
              >
                <Mail class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('platformAdmin.users.resendInvite') }}
              </button>
              <button
                v-if="u.status !== 'INVITED'"
                type="button"
                class="inline-flex h-10 flex-1 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9"
                @click="toggleDisabled(u)"
              >
                {{ u.status === 'DISABLED' ? t('platformAdmin.users.enableAccount') : t('platformAdmin.users.disableAccount') }}
              </button>
              <button
                type="button"
                :disabled="u.id === auth.user?.id"
                :title="
                  u.id === auth.user?.id
                    ? t('platformAdmin.users.cannotDeleteSelfTooltip')
                    : u.status === 'INVITED'
                      ? t('platformAdmin.users.revokeInviteTooltip')
                      : t('platformAdmin.users.deleteUserAria')
                "
                :aria-label="
                  u.status === 'INVITED'
                    ? t('platformAdmin.users.revokeInviteAria')
                    : t('platformAdmin.users.deleteUserAria')
                "
                class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-35 sm:h-9 sm:w-9"
                @click="deleteUser(u)"
              >
                <Trash2 class="h-4 w-4 sm:h-3.5 sm:w-3.5" aria-hidden="true" />
              </button>
            </div>
          </div>
          <div v-if="users.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.users.empty') }}
          </div>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.users.table.email') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.users.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.users.table.role') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.users.table.accessibleSites') }}</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('platformAdmin.users.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="u in usersPag.paginatedItems.value" :key="u.id" class="hover:bg-slate-800/30">
                <td class="max-w-[260px] px-4 py-3 font-mono text-slate-200">
                  <span class="block truncate" :title="u.email">{{ u.email }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3"><StatusBadge :status="u.status" size="sm" /></td>
                <td class="whitespace-nowrap px-4 py-3 text-slate-300">
                  {{ u.isPlatformAdmin ? t('platformAdmin.users.rolePlatformAdmin') : t('platformAdmin.users.roleStandardUser') }}
                </td>
                <td class="px-4 py-3">
                  <span
                    v-if="u.isPlatformAdmin"
                    class="inline-flex items-center gap-1 rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300"
                  >
                    <ShieldCheck class="h-3 w-3" aria-hidden="true" /> {{ t('platformAdmin.users.allSitesAdmin') }}
                  </span>
                  <div v-else-if="u.memberships && u.memberships.length > 0" class="flex flex-wrap gap-1.5">
                    <RouterLink
                      v-for="m in u.memberships"
                      :key="`${m.scopeType || 'SITE'}-${m.siteId}`"
                      :to="membershipRoute(m)"
                      class="inline-flex items-center gap-1.5 rounded-md border border-slate-700/80 bg-slate-950/70 px-2 py-0.5 text-[11px] text-slate-200 transition hover:border-indigo-500/50 hover:text-white"
                    >
                      <Share2 v-if="m.scopeType === 'PORTAL'" class="h-3 w-3 shrink-0 text-indigo-400" aria-hidden="true" />
                      <span>{{ membershipLabel(m) }}</span>
                      <span
                        class="rounded px-1 py-0.5 font-mono text-[10px]"
                        :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
                      >
                        {{ m.role }}
                      </span>
                    </RouterLink>
                  </div>
                  <span v-else class="text-slate-500">{{ t('platformAdmin.users.noSitesAssigned') }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      v-if="u.status === 'INVITED'"
                      type="button"
                      :disabled="resendingId === u.id"
                      class="inline-flex h-8 items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 text-[11px] font-medium text-amber-200 transition hover:bg-amber-500/20 disabled:opacity-50"
                      @click="resendInvite(u)"
                    >
                      <Mail class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('platformAdmin.users.resendInvite') }}
                    </button>
                    <button
                      v-if="u.status !== 'INVITED'"
                      type="button"
                      class="inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700"
                      @click="toggleDisabled(u)"
                    >
                      {{ u.status === 'DISABLED' ? t('platformAdmin.users.enableShort') : t('platformAdmin.users.disableShort') }}
                    </button>
                    <button
                      type="button"
                      :disabled="u.id === auth.user?.id"
                      class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-35"
                      :title="
                        u.id === auth.user?.id
                          ? t('platformAdmin.users.cannotDeleteSelfTooltip')
                          : u.status === 'INVITED'
                            ? t('platformAdmin.users.revokeInviteTooltip')
                            : t('platformAdmin.users.deleteUserAria')
                      "
                      :aria-label="
                        u.status === 'INVITED'
                          ? t('platformAdmin.users.revokeInviteAria')
                          : t('platformAdmin.users.deleteUserAria')
                      "
                      @click="deleteUser(u)"
                    >
                      <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="users.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('platformAdmin.users.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="usersPag.page.value"
          v-model:page-size="usersPag.pageSize.value"
          :total-items="usersPag.totalItems.value"
        />
      </template>
    </div>

    <Teleport to="body">
      <div
        v-if="showInvite"
        class="safe-top safe-bottom safe-x fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs"
        @click.self="showInvite = false"
      >
        <div class="w-full max-w-lg px-4 py-4">
          <div
            ref="inviteModalRef"
            role="dialog"
            aria-modal="true"
            aria-labelledby="invite-user-title"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-center justify-between gap-2 border-b border-slate-800 px-5 py-4 sm:px-6">
              <h2 id="invite-user-title" class="text-base font-semibold text-white">
                {{ t('platformAdmin.users.inviteModal.title') }}
              </h2>
              <button
                type="button"
                :aria-label="t('common.actions.closeModal')"
                class="flex h-9 w-9 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="showInvite = false"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createInvite">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
                <div>
                  <label for="invite-user-email" class="mb-1 block text-xs text-slate-400">
                    {{ t('platformAdmin.users.inviteModal.emailLabel') }}
                  </label>
                  <input
                    id="invite-user-email"
                    ref="inviteEmailInput"
                    v-model="inviteEmail"
                    type="email"
                    autocomplete="email"
                    placeholder="operator@example.com"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                    :class="inviteEmailErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                    @blur="inviteTouched = true"
                  />
                  <p v-if="inviteEmailErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ inviteEmailErr }}</p>
                </div>

                <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200">
                  <input v-model="inviteAdmin" type="checkbox" class="h-4 w-4 rounded border-slate-600 bg-slate-950 accent-indigo-500" />
                  {{ t('platformAdmin.users.inviteModal.grantAdminLabel') }}
                </label>

                <div
                  v-if="inviteAdmin"
                  class="rounded-xl border border-indigo-500/30 bg-indigo-500/10 px-3.5 py-2.5 text-xs text-indigo-200"
                >
                  {{ t('platformAdmin.users.inviteModal.adminNotice') }}
                </div>

                <div v-else class="space-y-3 border-t border-slate-800/80 pt-3.5">
                  <div>
                    <p class="text-xs font-medium text-slate-200">{{ t('platformAdmin.users.inviteModal.initialSitesTitle') }}</p>
                    <p class="mt-0.5 text-[11px] text-slate-400">
                      {{ t('platformAdmin.users.inviteModal.initialSitesDesc') }}
                    </p>
                  </div>

                  <div v-if="inviteMemberships.length > 0" class="divide-y divide-slate-800/80 rounded-xl border border-slate-800 bg-slate-950/60">
                    <div
                      v-for="m in inviteMemberships"
                      :key="m.siteId"
                      class="flex items-center justify-between gap-2 px-3 py-2 text-xs"
                    >
                      <span class="min-w-0 flex-1 truncate font-medium text-slate-100">{{ m.siteName }}</span>
                      <CustomSelect
                        v-model="m.role"
                        :options="SITE_ROLE_OPTIONS"
                        size="sm"
                        :aria-label="t('platformAdmin.users.inviteModal.siteRoleForAria', { siteName: m.siteName })"
                        class="w-36 shrink-0"
                      />
                      <button
                        type="button"
                        :aria-label="t('platformAdmin.users.inviteModal.removeSiteAria', { siteName: m.siteName })"
                        class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-rose-300 sm:h-7 sm:w-7"
                        @click="removeDraftMembership(m.siteId)"
                      >
                        <X class="h-3.5 w-3.5" aria-hidden="true" />
                      </button>
                    </div>
                  </div>

                  <div v-if="sites.length === 0" class="text-[11px] text-slate-500">
                    {{ t('platformAdmin.users.inviteModal.noSitesYet') }}
                  </div>
                  <div v-else-if="availableSiteOptions.length > 0" class="flex flex-col gap-2 sm:flex-row sm:items-center">
                    <CustomSelect
                      v-model="draftSiteId"
                      :options="availableSiteOptions"
                      :placeholder="t('platformAdmin.users.inviteModal.selectSitePlaceholder')"
                      :aria-label="t('platformAdmin.users.inviteModal.selectSiteAria')"
                      size="sm"
                      class="w-full min-w-0 sm:flex-1"
                    />
                    <div class="flex items-center gap-2">
                      <CustomSelect
                        v-model="draftRole"
                        :options="SITE_ROLE_OPTIONS"
                        :aria-label="t('platformAdmin.users.inviteModal.selectRoleAria')"
                        size="sm"
                        class="flex-1 sm:w-36 sm:flex-initial"
                      />
                      <button
                        type="button"
                        :disabled="!draftSiteId"
                        class="inline-flex h-10 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 disabled:cursor-not-allowed disabled:opacity-40 sm:h-8"
                        @click="addDraftMembership"
                      >
                        <Plus class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('platformAdmin.users.inviteModal.addButton') }}
                      </button>
                    </div>
                  </div>
                  <p v-else class="text-[11px] text-slate-500">{{ t('platformAdmin.users.inviteModal.allSitesAdded') }}</p>
                </div>
              </div>

              <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5 sm:px-6">
                <button
                  type="button"
                  class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 transition hover:bg-slate-800 sm:h-9"
                  @click="showInvite = false"
                >
                  {{ t('common.actions.cancel') }}
                </button>
                <button
                  type="submit"
                  :disabled="inviting"
                  class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
                >
                  {{
                    inviting
                      ? t('platformAdmin.users.inviteModal.sendingButton')
                      : t('platformAdmin.users.inviteModal.submitButton')
                  }}
                </button>
              </div>
            </form>
          </div>
        </div>
      </div>
    </Teleport>

    <DeleteConfirmModal
      :open="Boolean(userToDelete)"
      :title="
        userToDelete?.status === 'INVITED'
          ? t('platformAdmin.users.deleteModal.revokeTitle')
          : t('platformAdmin.users.deleteModal.deleteTitle')
      "
      :item-name="userToDelete?.email || ''"
      :description="
        userToDelete?.status === 'INVITED'
          ? t('platformAdmin.users.deleteModal.revokeDesc')
          : t('platformAdmin.users.deleteModal.deleteDesc')
      "
      @close="userToDelete = null"
      @confirm="confirmDeleteUser"
    />
  </div>
</template>
