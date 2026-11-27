<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { AlertTriangle, KeyRound, Trash2, X } from 'lucide-vue-next'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import { useAlarmStore } from '../../stores/alarms'
import { useToastStore } from '../../stores/toast'

const auth = useAuthStore()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const toast = useToastStore()
const router = useRouter()

const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const error = ref<string | null>(null)
const saving = ref(false)

// Self-delete state
const showDeleteModal = ref(false)
const confirmEmail = ref('')
const deletePassword = ref('')
const deleteError = ref<string | null>(null)
const deleting = ref(false)
const confirmEmailInput = ref<HTMLInputElement | null>(null)

const operatorSites = computed(() =>
  siteStore.sites.filter((s) => s.role === 'SITE_OPERATOR'),
)
const operatorSiteNames = computed(() =>
  operatorSites.value.map((s) => s.name).join(', '),
)

const userEmail = computed(() => auth.user?.email || '')
const emailMatches = computed(
  () =>
    userEmail.value.length > 0 &&
    confirmEmail.value.trim().toLowerCase() === userEmail.value.toLowerCase(),
)
const canSubmitDelete = computed(
  () => emailMatches.value && deletePassword.value.length > 0 && !deleting.value,
)

watch(showDeleteModal, async (open) => {
  if (open) {
    confirmEmail.value = ''
    deletePassword.value = ''
    deleteError.value = null
    await nextTick()
    confirmEmailInput.value?.focus()
  }
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && showDeleteModal.value && !deleting.value) {
    showDeleteModal.value = false
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  if (!auth.isPlatformAdmin && siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

async function onChangePassword() {
  error.value = null
  if (newPassword.value !== confirmPassword.value) {
    error.value = 'New passwords do not match'
    return
  }
  saving.value = true
  try {
    await auth.changePassword(currentPassword.value, newPassword.value)
    await router.push('/password-changed')
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Password change failed'
  } finally {
    saving.value = false
  }
}

async function onDeleteProfile() {
  if (!canSubmitDelete.value) return
  deleteError.value = null
  deleting.value = true
  try {
    await auth.deleteOwnAccount(deletePassword.value)
    showDeleteModal.value = false
    siteStore.stopPolling()
    siteStore.sites = []
    alarmStore.stopPolling()
    toast.success('Your profile has been permanently deleted.')
    await router.push('/login')
  } catch (err) {
    deleteError.value = err instanceof Error ? err.message : 'Failed to delete profile'
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">Profile & Password</h1>
      <p class="mt-0.5 text-xs text-slate-400">View your account details, update your sign-in credentials, or manage your profile.</p>
    </div>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <h2 class="text-base font-semibold text-white">Account Profile</h2>
      <dl class="mt-4 space-y-3 text-sm">
        <div class="flex flex-col gap-0.5 sm:flex-row sm:items-center sm:justify-between">
          <dt class="text-xs text-slate-400 sm:text-sm">Email</dt>
          <dd class="break-all font-mono text-sm text-slate-200">{{ auth.user?.email }}</dd>
        </div>
        <div class="flex flex-col gap-0.5 border-t border-slate-800/70 pt-3 sm:flex-row sm:items-center sm:justify-between">
          <dt class="text-xs text-slate-400 sm:text-sm">Platform Role</dt>
          <dd class="text-sm font-medium text-slate-200">{{ auth.isPlatformAdmin ? 'Platform Admin' : 'Standard User' }}</dd>
        </div>
      </dl>
    </section>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="mb-4 flex items-center gap-2">
        <KeyRound class="h-4 w-4 text-sky-400" />
        <h2 class="text-base font-semibold text-white">Change Password</h2>
      </div>
      <form class="space-y-4" @submit.prevent="onChangePassword">
        <div>
          <label class="mb-1.5 block text-xs font-medium text-slate-400">Current Password</label>
          <input
            v-model="currentPassword"
            type="password"
            autocomplete="current-password"
            required
            class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
          />
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1.5 block text-xs font-medium text-slate-400">New Password (min 8 chars)</label>
            <input
              v-model="newPassword"
              type="password"
              autocomplete="new-password"
              minlength="8"
              required
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-xs font-medium text-slate-400">Confirm New Password</label>
            <input
              v-model="confirmPassword"
              type="password"
              autocomplete="new-password"
              minlength="8"
              required
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
            />
          </div>
        </div>
        <p v-if="error" class="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-xs text-rose-200">{{ error }}</p>
        <div class="pt-1">
          <button
            type="submit"
            :disabled="saving"
            class="w-full rounded-lg bg-sky-500 px-4 py-2.5 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 disabled:opacity-50 sm:w-auto sm:py-2"
          >
            {{ saving ? 'Updating...' : 'Update Password' }}
          </button>
        </div>
      </form>
    </section>

    <!-- Self-Delete Danger Zone (Standard Users / Site Operators) -->
    <section
      v-if="!auth.isPlatformAdmin"
      class="rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:p-5"
    >
      <div class="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
        <div class="space-y-2">
          <div class="flex items-center gap-2">
            <Trash2 class="h-4 w-4 text-rose-400" />
            <h2 class="text-base font-semibold text-rose-200">Delete Profile</h2>
          </div>
          <p class="text-xs leading-relaxed text-slate-300">
            Permanently delete your WireDeck account, credentials, active sessions, and all site memberships. This action cannot be undone.
          </p>
          <p
            v-if="operatorSites.length > 0"
            class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-200"
          >
            You are currently a Site Operator on {{ operatorSites.length }} site{{ operatorSites.length === 1 ? '' : 's' }}
            (<span class="font-medium text-amber-100">{{ operatorSiteNames }}</span>).
            Deleting your profile will not delete any sites - other Site Operators and Platform Administrators can still access and maintain them.
          </p>
          <p v-else class="text-xs text-slate-400">
            Sites you have access to will not be deleted - other Site Operators and Platform Administrators retain full access.
          </p>
        </div>
        <button
          type="button"
          class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-rose-500/50 bg-rose-600/20 px-4 text-xs font-semibold text-rose-200 transition hover:bg-rose-600 hover:text-white"
          @click="showDeleteModal = true"
        >
          <Trash2 class="h-3.5 w-3.5" />
          Delete My Profile
        </button>
      </div>
    </section>

    <!-- Self-Delete Confirmation Modal -->
    <Teleport to="body">
      <div
        v-if="showDeleteModal"
        role="dialog"
        aria-modal="true"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="!deleting && (showDeleteModal = false)"
      >
        <div class="max-h-[90dvh] w-full max-w-md overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl">
          <div class="flex items-center justify-between border-b border-slate-800 px-5 py-4">
            <div class="flex min-w-0 items-center gap-3">
              <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-500/15 text-rose-400">
                <AlertTriangle class="h-4 w-4" />
              </div>
              <h3 class="truncate text-sm font-semibold text-white">Delete Your Profile</h3>
            </div>
            <button
              type="button"
              aria-label="Close modal"
              :disabled="deleting"
              class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white disabled:opacity-40"
              @click="showDeleteModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <form class="contents" @submit.prevent="onDeleteProfile">
            <div class="space-y-3.5 px-5 py-4 text-xs leading-relaxed text-slate-300">
              <p>
                This will permanently remove your account and sign you out immediately. You will lose access to all assigned sites.
              </p>
              <p
                v-if="operatorSites.length > 0"
                class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-amber-200"
              >
                Your {{ operatorSites.length }} operated site{{ operatorSites.length === 1 ? '' : 's' }} will remain intact for other Site Operators and Platform Administrators.
              </p>

              <div class="space-y-1.5">
                <label class="block text-[11px] text-slate-300">
                  Type your email address to confirm:
                  <code class="ml-1 break-all rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">{{ userEmail }}</code>
                </label>
                <input
                  ref="confirmEmailInput"
                  v-model="confirmEmail"
                  type="email"
                  autocomplete="off"
                  spellcheck="false"
                  :placeholder="userEmail"
                  class="h-9 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-xs text-white placeholder:text-slate-600 focus:border-rose-400 focus:outline-none"
                />
              </div>

              <div class="space-y-1.5">
                <label class="block text-[11px] text-slate-300">Current Password</label>
                <input
                  v-model="deletePassword"
                  type="password"
                  autocomplete="current-password"
                  required
                  placeholder="Enter your current password"
                  class="h-9 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder:text-slate-600 focus:border-rose-400 focus:outline-none"
                />
              </div>

              <p
                v-if="deleteError"
                class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
              >
                {{ deleteError }}
              </p>
            </div>

            <div class="flex items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
              <button
                type="button"
                :disabled="deleting"
                class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-700 disabled:opacity-40"
                @click="showDeleteModal = false"
              >
                Cancel
              </button>
              <button
                type="submit"
                :disabled="!canSubmitDelete"
                class="inline-flex h-9 items-center justify-center rounded-lg bg-rose-600 px-4 text-xs font-semibold leading-none text-white transition hover:bg-rose-500 disabled:opacity-40"
              >
                {{ deleting ? 'Deleting...' : 'Permanently Delete Profile' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>
  </div>
</template>
