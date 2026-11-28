<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, KeyRound, Loader2 } from 'lucide-vue-next'
import { useAuthStore } from '../../stores/auth'
import { useLegalStore } from '../../stores/legal'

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
  if (invalidReason.value === 'EXPIRED') return 'Activation Link Expired'
  if (invalidReason.value === 'USED') return 'Activation Link Already Used'
  return 'Invalid Activation Link'
})

const invalidMessage = computed(() => {
  if (invalidReason.value === 'EXPIRED') {
    return 'This account activation link has expired (links are valid for 48 hours). Ask your administrator to send a new invitation email before the pending invite is removed after 168 hours.'
  }
  if (invalidReason.value === 'USED') {
    return 'This account has already been activated. You can sign in using your email and password.'
  }
  return 'This account activation link is invalid or incomplete. Please check the link from your email or contact your administrator.'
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
    error.value = 'Passwords do not match'
    return
  }
  if (legal.hasLegalDocs && !acceptedLegal.value) {
    error.value = 'You must accept the legal documents to activate your account'
    return
  }
  submitting.value = true
  try {
    await auth.acceptInvite(token.value, password.value, acceptedLegal.value)
    stage.value = 'success'
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Failed to activate account'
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
  <div class="safe-top safe-bottom flex min-h-dvh items-center justify-center bg-slate-950 p-4">
    <div class="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/90 p-6 shadow-2xl sm:p-7">
      <!-- Checking token -->
      <div v-if="stage === 'checking'" class="flex flex-col items-center py-6 text-center">
        <Loader2 class="mb-3 h-8 w-8 animate-spin text-sky-400" />
        <h1 class="text-base font-semibold text-white">Verifying Activation Link</h1>
        <p class="mt-1 text-xs text-slate-400">Please wait while we check your invitation link...</p>
      </div>

      <!-- Invalid / Expired / Already Used -->
      <div v-else-if="stage === 'invalid'" class="space-y-5">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-rose-500/20 text-rose-400">
            <AlertTriangle class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">{{ invalidTitle }}</h1>
            <p class="text-xs text-slate-400">Unable to activate account</p>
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
          Go to Login
        </button>
      </div>

      <!-- Activation Success -->
      <div v-else-if="stage === 'success'" class="space-y-5">
        <div class="flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400">
            <CheckCircle2 class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">Account Activated</h1>
            <p class="text-xs text-slate-400">Your password has been saved</p>
          </div>
        </div>
        <p class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs leading-relaxed text-emerald-200">
          Your WireDeck account is now active. You can sign in using your email and new password.
        </p>
        <button
          type="button"
          class="w-full rounded-lg bg-emerald-500 py-2 text-sm font-medium text-slate-950 hover:bg-emerald-400"
          @click="goToLogin"
        >
          Go to Login
        </button>
      </div>

      <!-- Valid link: Set Password Form -->
      <template v-else>
        <div class="mb-6 flex items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400">
            <KeyRound class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-lg font-semibold text-white">Accept Invitation</h1>
            <p class="text-xs text-slate-400">Set your WireDeck account password</p>
          </div>
        </div>

        <form class="space-y-4" @submit.prevent="onSubmit">
          <div v-if="invitedEmail">
            <label class="mb-1.5 block text-xs font-medium text-slate-400">Email</label>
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
            <label class="mb-1.5 block text-xs font-medium text-slate-300">New Password (min 8 chars)</label>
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
            <label class="mb-1.5 block text-xs font-medium text-slate-300">Confirm Password</label>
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
              <span>
                I have read and agree to the
                <a
                  v-if="legal.termsLinkHref"
                  :href="legal.termsLinkHref"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-sky-400 underline decoration-sky-400/50 underline-offset-2 hover:text-sky-300"
                  @click.stop
                >Terms of Service</a><template v-if="legal.termsLinkHref && legal.privacyLinkHref"> and </template><a
                  v-if="legal.privacyLinkHref"
                  :href="legal.privacyLinkHref"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="font-medium text-sky-400 underline decoration-sky-400/50 underline-offset-2 hover:text-sky-300"
                  @click.stop
                >Privacy Policy</a>.
              </span>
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
            {{ submitting ? 'Activating...' : 'Activate Account' }}
          </button>
        </form>
      </template>
    </div>
  </div>
</template>
