<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { AlertTriangle, KeyRound, Trash2, X } from 'lucide-vue-next'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import { useAlarmStore } from '../../stores/alarms'
import { useToastStore } from '../../stores/toast'

const { t } = useI18n()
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
const deleteModalRef = ref<HTMLElement | null>(null)
const deleteTriggerRef = ref<HTMLButtonElement | null>(null)

const operatorSites = computed(() =>
  siteStore.sites.filter((s) => s.role === 'SITE_OPERATOR'),
)
const operatorSiteNames = computed(() => {
  const names = operatorSites.value.map((s) => siteStore.displayName(s))
  if (names.length <= 3) return names.join(', ')
  return `${names.slice(0, 3).join(', ')} ${t('nav.profile.moreSites', { count: names.length - 3 })}`
})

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
  } else {
    await nextTick()
    deleteTriggerRef.value?.focus()
  }
})

function onKeydown(e: KeyboardEvent) {
  if (!showDeleteModal.value) return
  if (e.key === 'Escape' && !deleting.value) {
    showDeleteModal.value = false
    return
  }
  if (e.key === 'Tab' && deleteModalRef.value) {
    const focusables = Array.from(
      deleteModalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])',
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
    error.value = t('nav.profile.passwordsMismatch')
    return
  }
  saving.value = true
  try {
    await auth.changePassword(currentPassword.value, newPassword.value)
    await router.push('/password-changed')
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('nav.profile.passwordChangeFailed')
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
    toast.success(t('nav.profile.deleteSuccessToast'))
    await router.push('/login')
  } catch (err) {
    deleteError.value = err instanceof Error ? err.message : t('nav.profile.deleteFailed')
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('nav.profile.title') }}</h1>
      <p class="mt-0.5 text-xs text-slate-400">{{ t('nav.profile.subtitle') }}</p>
    </div>

    <div class="grid grid-cols-1 gap-5 xl:grid-cols-12">
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-5 xl:self-start">
        <h2 class="text-sm font-semibold text-white">{{ t('nav.profile.accountTitle') }}</h2>
        <dl class="mt-4 space-y-3 text-sm">
          <div class="flex flex-col gap-0.5 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
            <dt class="shrink-0 text-xs text-slate-400 sm:text-sm">{{ t('nav.profile.email') }}</dt>
            <dd class="min-w-0 break-all font-mono text-sm text-slate-200 sm:text-right">{{ auth.user?.email }}</dd>
          </div>
          <div class="flex flex-col gap-0.5 border-t border-slate-800/70 pt-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
            <dt class="shrink-0 text-xs text-slate-400 sm:text-sm">{{ t('nav.profile.platformRole') }}</dt>
            <dd class="text-sm font-medium text-slate-200 sm:text-right">
              {{ auth.isPlatformAdmin ? t('nav.profile.rolePlatformAdmin') : t('nav.profile.roleStandardUser') }}
            </dd>
          </div>
        </dl>
      </section>

      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-7">
        <div class="mb-4 flex items-center gap-2">
          <KeyRound class="h-4 w-4 text-sky-400" aria-hidden="true" />
          <h2 class="text-sm font-semibold text-white">{{ t('nav.profile.changePasswordTitle') }}</h2>
        </div>
        <form class="space-y-4" @submit.prevent="onChangePassword">
          <div>
            <label for="profile-current-password" class="mb-1.5 block text-xs font-medium text-slate-400">
              {{ t('nav.profile.currentPassword') }}
            </label>
            <input
              id="profile-current-password"
              v-model="currentPassword"
              type="password"
              autocomplete="current-password"
              required
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-sm text-white focus:border-sky-500 sm:h-9"
            />
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label for="profile-new-password" class="mb-1.5 block text-xs font-medium text-slate-400">
                {{ t('nav.profile.newPassword') }}
              </label>
              <input
                id="profile-new-password"
                v-model="newPassword"
                type="password"
                autocomplete="new-password"
                minlength="8"
                required
                class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-sm text-white focus:border-sky-500 sm:h-9"
              />
            </div>
            <div>
              <label for="profile-confirm-password" class="mb-1.5 block text-xs font-medium text-slate-400">
                {{ t('nav.profile.confirmNewPassword') }}
              </label>
              <input
                id="profile-confirm-password"
                v-model="confirmPassword"
                type="password"
                autocomplete="new-password"
                minlength="8"
                required
                class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-sm text-white focus:border-sky-500 sm:h-9"
              />
            </div>
          </div>
          <p v-if="error" role="alert" class="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-xs text-rose-200">{{ error }}</p>
          <div class="pt-1">
            <button
              type="submit"
              :disabled="saving"
              class="inline-flex h-10 w-full items-center justify-center rounded-lg bg-sky-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 disabled:opacity-50 sm:h-9 sm:w-auto"
            >
              {{ saving ? t('nav.profile.updatingPassword') : t('nav.profile.updatePassword') }}
            </button>
          </div>
        </form>
      </section>
    </div>

    <!-- Self-Delete Danger Zone (Standard Users / Site Operators) -->
    <section
      v-if="!auth.isPlatformAdmin"
      class="rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:p-5"
    >
      <div class="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
        <div class="max-w-3xl space-y-2">
          <div class="flex items-center gap-2">
            <Trash2 class="h-4 w-4 text-rose-400" aria-hidden="true" />
            <h2 class="text-sm font-semibold text-rose-200">{{ t('nav.profile.deleteProfileTitle') }}</h2>
          </div>
          <p class="text-xs leading-relaxed text-slate-300">
            {{ t('nav.profile.deleteProfileDesc') }}
          </p>
          <p
            v-if="operatorSites.length > 0"
            class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-200"
          >
            {{ t('nav.profile.deleteOperatorNotice', { count: operatorSites.length, sites: operatorSiteNames }, operatorSites.length) }}
          </p>
          <p v-else class="text-xs text-slate-400">
            {{ t('nav.profile.deleteNoSitesNotice') }}
          </p>
        </div>
        <button
          ref="deleteTriggerRef"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-rose-500/50 bg-rose-600/20 px-4 text-xs font-semibold text-rose-200 transition hover:bg-rose-600 hover:text-white sm:h-9"
          @click="showDeleteModal = true"
        >
          <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('nav.profile.deleteProfileButton') }}
        </button>
      </div>
    </section>

    <!-- Self-Delete Confirmation Modal -->
    <Teleport to="body">
      <div
        v-if="showDeleteModal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="delete-profile-modal-title"
        class="safe-top safe-bottom fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="!deleting && (showDeleteModal = false)"
      >
        <div
          ref="deleteModalRef"
          class="flex max-h-[90dvh] w-full max-w-md flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <div class="flex min-w-0 items-center gap-3">
              <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-500/15 text-rose-400">
                <AlertTriangle class="h-4 w-4" aria-hidden="true" />
              </div>
              <h3 id="delete-profile-modal-title" class="truncate text-sm font-semibold text-white">
                {{ t('nav.profile.deleteModalTitle') }}
              </h3>
            </div>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              :disabled="deleting"
              class="-mr-1 flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white disabled:opacity-40 sm:h-8 sm:w-8"
              @click="showDeleteModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <form class="flex min-h-0 flex-1 flex-col" @submit.prevent="onDeleteProfile">
            <div class="min-h-0 flex-1 space-y-3.5 overflow-y-auto px-5 py-4 text-xs leading-relaxed text-slate-300">
              <p>{{ t('nav.profile.deleteModalWarning') }}</p>
              <p
                v-if="operatorSites.length > 0"
                class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-amber-200"
              >
                {{ t('nav.profile.deleteModalOperatorNotice', { count: operatorSites.length }, operatorSites.length) }}
              </p>

              <div class="space-y-1.5">
                <label for="delete-confirm-email" class="block text-[11px] text-slate-300">
                  {{ t('nav.profile.deleteModalEmailLabel') }}:
                  <code class="ml-1 break-all rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">{{ userEmail }}</code>
                </label>
                <input
                  id="delete-confirm-email"
                  ref="confirmEmailInput"
                  v-model="confirmEmail"
                  type="email"
                  autocomplete="off"
                  spellcheck="false"
                  :placeholder="userEmail"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-xs text-white placeholder:text-slate-600 focus:border-rose-400 sm:h-9"
                />
              </div>

              <div class="space-y-1.5">
                <label for="delete-confirm-password" class="block text-[11px] text-slate-300">
                  {{ t('nav.profile.deleteModalPasswordLabel') }}
                </label>
                <input
                  id="delete-confirm-password"
                  v-model="deletePassword"
                  type="password"
                  autocomplete="current-password"
                  required
                  :placeholder="t('nav.profile.deleteModalPasswordPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder:text-slate-600 focus:border-rose-400 sm:h-9"
                />
              </div>

              <p
                v-if="deleteError"
                role="alert"
                class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
              >
                {{ deleteError }}
              </p>
            </div>

            <div class="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
              <button
                type="button"
                :disabled="deleting"
                class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-700 disabled:opacity-40 sm:h-9"
                @click="showDeleteModal = false"
              >
                {{ t('common.actions.cancel') }}
              </button>
              <button
                type="submit"
                :disabled="!canSubmitDelete"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-rose-600 px-4 text-xs font-semibold leading-none text-white transition hover:bg-rose-500 disabled:opacity-40 sm:h-9"
              >
                {{ deleting ? t('common.actions.deleting') : t('nav.profile.deleteConfirmButton') }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>
  </div>
</template>
