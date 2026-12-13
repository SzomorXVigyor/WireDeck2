<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, KeyRound, Loader2 } from 'lucide-vue-next'
import AuthShell from '../../components/AuthShell.vue'
import { useAuthStore } from '../../stores/auth'
import { useLegalStore } from '../../stores/legal'

const { t } = useI18n()
const auth = useAuthStore()
const legal = useLegalStore()
const route = useRoute()
const router = useRouter()

const token = ref(typeof route.query.token === 'string' ? route.query.token.trim() : '')
const stage = ref<'checking' | 'invalid' | 'ready' | 'success'>('checking')
const invalidReason = ref<string>('INVALID')

const invitedEmail = ref('')
const password = ref('')
const confirm = ref('')
const acceptedLegal = ref(false)
const error = ref<string | null>(null)
const submitting = ref(false)

const canSubmit = computed(() => {
  if (submitting.value) return false
  if (legal.hasLegalDocs && !acceptedLegal.value) return false
  return true
})

const invalidTitle = computed(() => {
  if (invalidReason.value === 'EXPIRED') return t('auth.acceptInvite.expiredTitle')
  if (invalidReason.value === 'USED') return t('auth.acceptInvite.usedTitle')
  return t('auth.acceptInvite.invalidTitle')
})

const invalidMessage = computed(() => {
  if (invalidReason.value === 'EXPIRED') return t('auth.acceptInvite.expiredMessage')
  if (invalidReason.value === 'USED') return t('auth.acceptInvite.usedMessage')
  return t('auth.acceptInvite.invalidMessage')
})

onMounted(async () => {
  if (!token.value) {
    invalidReason.value = 'INVALID'
    stage.value = 'invalid'
    return
  }
  try {
    const [res] = await Promise.all([
      auth.verifyToken(token.value, 'INVITE'),
      legal.load(),
    ])
    if (res.valid) {
      invitedEmail.value = res.email || ''
      stage.value = 'ready'
    } else {
      invalidReason.value = res.reason || 'INVALID'
      stage.value = 'invalid'
    }
  } catch {
    invalidReason.value = 'INVALID'
    stage.value = 'invalid'
  }
})

async function onSubmit() {
  error.value = null
  if (password.value !== confirm.value) {
    error.value = t('auth.acceptInvite.passwordsMismatch')
    return
  }
  if (legal.hasLegalDocs && !acceptedLegal.value) {
    error.value = t('auth.acceptInvite.mustAcceptLegal')
    return
  }
  submitting.value = true
  try {
    await auth.acceptInvite(token.value, password.value, acceptedLegal.value)
    stage.value = 'success'
  } catch (err) {
    const msg = err instanceof Error ? err.message : t('auth.acceptInvite.activationFailed')
    if (msg.toLowerCase().includes('invalid or expired token')) {
      invalidReason.value = 'EXPIRED'
      stage.value = 'invalid'
    } else {
      error.value = msg
    }
  } finally {
    submitting.value = false
  }
}

async function goToLogin() {
  if (auth.isAuthenticated) {
    await auth.logout()
  }
  await router.push('/login')
}
</script>

<template>
  <AuthShell>
    <!-- Checking token -->
    <div v-if="stage === 'checking'" role="status" aria-live="polite" class="flex flex-col items-center py-6 text-center">
      <Loader2 class="mb-3 h-8 w-8 animate-spin text-sky-400" aria-hidden="true" />
      <h1 class="text-base font-semibold text-white">{{ t('auth.acceptInvite.checkingTitle') }}</h1>
      <p class="mt-1 text-xs text-slate-400">{{ t('auth.acceptInvite.checkingSubtitle') }}</p>
    </div>

    <!-- Invalid / Expired / Already Used -->
    <div v-else-if="stage === 'invalid'" class="space-y-5">
      <div class="flex items-center gap-3">
        <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-rose-500/20 text-rose-400" aria-hidden="true">
          <AlertTriangle class="h-5 w-5" />
        </div>
        <div class="min-w-0">
          <h1 class="text-lg font-semibold text-white">{{ invalidTitle }}</h1>
          <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.invalidSubtitle') }}</p>
        </div>
      </div>
      <p role="alert" class="rounded-lg border border-rose-500/30 bg-rose-500/10 p-3 text-xs leading-relaxed text-rose-200">
        {{ invalidMessage }}
      </p>
      <button
        type="button"
        class="min-h-11 w-full rounded-lg bg-sky-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-sky-400 sm:min-h-10"
        @click="goToLogin"
      >
        {{ t('auth.acceptInvite.goToLogin') }}
      </button>
    </div>

    <!-- Activation Success -->
    <div v-else-if="stage === 'success'" class="space-y-5">
      <div class="flex items-center gap-3">
        <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400" aria-hidden="true">
          <CheckCircle2 class="h-5 w-5" />
        </div>
        <div class="min-w-0">
          <h1 class="text-lg font-semibold text-white">{{ t('auth.acceptInvite.successTitle') }}</h1>
          <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.successSubtitle') }}</p>
        </div>
      </div>
      <p role="status" class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs leading-relaxed text-emerald-200">
        {{ t('auth.acceptInvite.successMessage') }}
      </p>
      <button
        type="button"
        class="min-h-11 w-full rounded-lg bg-sky-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-sky-400 sm:min-h-10"
        @click="goToLogin"
      >
        {{ t('auth.acceptInvite.goToLogin') }}
      </button>
    </div>

    <!-- Valid link: Set Password Form -->
    <template v-else>
      <div class="mb-6 flex items-center gap-3">
        <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400" aria-hidden="true">
          <KeyRound class="h-5 w-5" />
        </div>
        <div class="min-w-0">
          <h1 class="text-lg font-semibold text-white">{{ t('auth.acceptInvite.formTitle') }}</h1>
          <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.formSubtitle') }}</p>
        </div>
      </div>

      <form class="space-y-4" @submit.prevent="onSubmit">
        <div v-if="invitedEmail">
          <label for="invite-email" class="mb-1.5 block text-xs font-medium text-slate-400">
            {{ t('auth.acceptInvite.email') }}
          </label>
          <input
            id="invite-email"
            :value="invitedEmail"
            type="email"
            disabled
            readonly
            tabindex="-1"
            autocomplete="username"
            class="min-h-11 w-full cursor-not-allowed rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-2 font-mono text-sm text-slate-400 opacity-85 sm:min-h-10"
          />
        </div>
        <div>
          <label for="invite-password" class="mb-1.5 block text-xs font-medium text-slate-300">
            {{ t('auth.acceptInvite.newPassword') }}
          </label>
          <input
            id="invite-password"
            v-model="password"
            type="password"
            minlength="8"
            required
            autocomplete="new-password"
            class="min-h-11 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 sm:min-h-10"
          />
        </div>
        <div>
          <label for="invite-confirm" class="mb-1.5 block text-xs font-medium text-slate-300">
            {{ t('auth.acceptInvite.confirmPassword') }}
          </label>
          <input
            id="invite-confirm"
            v-model="confirm"
            type="password"
            minlength="8"
            required
            autocomplete="new-password"
            class="min-h-11 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 sm:min-h-10"
          />
        </div>

        <div
          v-if="legal.hasLegalDocs"
          class="border-t border-slate-800/80 pt-3.5"
        >
          <label class="flex cursor-pointer items-start gap-2.5 text-xs leading-relaxed text-slate-300">
            <input
              v-model="acceptedLegal"
              type="checkbox"
              required
              class="mt-0.5 h-4 w-4 shrink-0 rounded border-slate-600 bg-slate-900 accent-sky-600"
            />
            <i18n-t
              v-if="legal.termsLinkHref && legal.privacyLinkHref"
              keypath="auth.acceptInvite.agreeBoth"
              tag="span"
            >
              <template #terms>
                <a
                  :href="legal.termsLinkHref"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-sky-400 underline decoration-sky-400/50 underline-offset-2 hover:text-sky-300"
                  @click.stop
                >{{ t('auth.login.termsOfService') }}</a>
              </template>
              <template #privacy>
                <a
                  :href="legal.privacyLinkHref"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-sky-400 underline decoration-sky-400/50 underline-offset-2 hover:text-sky-300"
                  @click.stop
                >{{ t('auth.login.privacyPolicy') }}</a>
              </template>
            </i18n-t>
            <i18n-t
              v-else
              keypath="auth.acceptInvite.agreeSingle"
              tag="span"
            >
              <template #doc>
                <a
                  :href="(legal.termsLinkHref || legal.privacyLinkHref)!"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-sky-400 underline decoration-sky-400/50 underline-offset-2 hover:text-sky-300"
                  @click.stop
                >{{ legal.termsLinkHref ? t('auth.login.termsOfService') : t('auth.login.privacyPolicy') }}</a>
              </template>
            </i18n-t>
          </label>
        </div>

        <p v-if="error" role="alert" class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
          {{ error }}
        </p>
        <button
          type="submit"
          :disabled="!canSubmit"
          class="min-h-11 w-full rounded-lg bg-emerald-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-emerald-400 disabled:opacity-50 sm:min-h-10"
        >
          {{ submitting ? t('auth.acceptInvite.submitting') : t('auth.acceptInvite.submit') }}
        </button>
      </form>
    </template>
  </AuthShell>
</template>
