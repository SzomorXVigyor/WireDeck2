<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, KeyRound, Loader2 } from 'lucide-vue-next'
import LanguageSwitcher from '../../components/LanguageSwitcher.vue'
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
  <div class="safe-top safe-bottom relative flex min-h-dvh items-center justify-center bg-slate-950 p-4 pt-16 sm:pt-4">
    <div class="absolute left-4 top-4 z-20 sm:left-6 sm:top-5">
      <LanguageSwitcher variant="compact" align="left" />
    </div>

    <div class="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/90 p-6 shadow-2xl sm:p-7">
      <!-- Checking token -->
      <div v-if="stage === 'checking'" class="flex flex-col items-center py-6 text-center">
        <Loader2 class="mb-3 h-8 w-8 animate-spin text-sky-400" />
        <h1 class="text-base font-semibold text-white">{{ t('auth.acceptInvite.checkingTitle') }}</h1>
        <p class="mt-1 text-xs text-slate-400">{{ t('auth.acceptInvite.checkingSubtitle') }}</p>
      </div>

      <!-- Invalid / Expired / Already Used -->
      <div v-else-if="stage === 'invalid'" class="space-y-5">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-rose-500/20 text-rose-400">
            <AlertTriangle class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">{{ invalidTitle }}</h1>
            <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.invalidSubtitle') }}</p>
          </div>
        </div>
        <p class="rounded-lg border border-rose-500/30 bg-rose-500/10 p-3 text-xs leading-relaxed text-rose-200">
          {{ invalidMessage }}
        </p>
        <button
          type="button"
          class="w-full rounded-lg bg-sky-500 py-2 text-sm font-medium text-slate-950 hover:bg-sky-400"
          @click="goToLogin"
        >
          {{ t('auth.acceptInvite.goToLogin') }}
        </button>
      </div>

      <!-- Activation Success -->
      <div v-else-if="stage === 'success'" class="space-y-5">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400">
            <CheckCircle2 class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">{{ t('auth.acceptInvite.successTitle') }}</h1>
            <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.successSubtitle') }}</p>
          </div>
        </div>
        <p class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs leading-relaxed text-emerald-200">
          {{ t('auth.acceptInvite.successMessage') }}
        </p>
        <button
          type="button"
          class="w-full rounded-lg bg-emerald-500 py-2 text-sm font-medium text-slate-950 hover:bg-emerald-400"
          @click="goToLogin"
        >
          {{ t('auth.acceptInvite.goToLogin') }}
        </button>
      </div>

      <!-- Valid link: Set Password Form -->
      <template v-else>
        <div class="mb-6 flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400">
            <KeyRound class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">{{ t('auth.acceptInvite.formTitle') }}</h1>
            <p class="text-xs text-slate-400">{{ t('auth.acceptInvite.formSubtitle') }}</p>
          </div>
        </div>

        <form class="space-y-4" @submit.prevent="onSubmit">
          <div v-if="invitedEmail">
            <label class="mb-1.5 block text-xs font-medium text-slate-400">{{ t('auth.acceptInvite.email') }}</label>
            <input
              :value="invitedEmail"
              type="email"
              disabled
              readonly
              tabindex="-1"
              autocomplete="username"
              class="w-full cursor-not-allowed rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-2 font-mono text-sm text-slate-400 opacity-80"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-xs font-medium text-slate-300">{{ t('auth.acceptInvite.newPassword') }}</label>
            <input
              v-model="password"
              type="password"
              minlength="8"
              required
              autocomplete="new-password"
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1.5 block text-xs font-medium text-slate-300">{{ t('auth.acceptInvite.confirmPassword') }}</label>
            <input
              v-model="confirm"
              type="password"
              minlength="8"
              required
              autocomplete="new-password"
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
            />
          </div>

          <div
            v-if="legal.hasLegalDocs"
            class="rounded-lg border border-slate-800 bg-slate-950/60 p-3"
          >
            <label class="flex cursor-pointer items-start gap-2.5 text-xs leading-relaxed text-slate-300">
              <input
                v-model="acceptedLegal"
                type="checkbox"
                required
                class="mt-0.5 h-4 w-4 shrink-0 rounded border-slate-600 bg-slate-900 accent-emerald-500"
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

          <p v-if="error" class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
            {{ error }}
          </p>
          <button
            type="submit"
            :disabled="!canSubmit"
            class="w-full rounded-lg bg-emerald-500 py-2 text-sm font-medium text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
          >
            {{ submitting ? t('auth.acceptInvite.submitting') : t('auth.acceptInvite.submit') }}
          </button>
        </form>
      </template>
    </div>
  </div>
</template>
