<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Mail } from 'lucide-vue-next'
import AuthShell from '../../components/AuthShell.vue'
import { useAuthStore } from '../../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const email = ref('')
const submitted = ref(false)
const submitting = ref(false)
const error = ref<string | null>(null)

async function onSubmit() {
  error.value = null
  submitting.value = true
  try {
    await auth.forgotPassword(email.value)
    submitted.value = true
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('auth.forgotPassword.requestFailed')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <AuthShell>
    <div class="mb-6 flex items-center gap-3">
      <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-sky-500/20 text-sky-400" aria-hidden="true">
        <Mail class="h-5 w-5" />
      </div>
      <div class="min-w-0">
        <h1 class="text-lg font-semibold text-white">{{ t('auth.forgotPassword.title') }}</h1>
        <p class="text-xs text-slate-400">{{ t('auth.forgotPassword.subtitle') }}</p>
      </div>
    </div>

    <div
      v-if="submitted"
      role="status"
      class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs leading-relaxed text-emerald-200"
    >
      <i18n-t keypath="auth.forgotPassword.sentNotice" tag="span">
        <template #email>
          <strong>{{ email }}</strong>
        </template>
      </i18n-t>
    </div>

    <form v-else class="space-y-4" @submit.prevent="onSubmit">
      <div>
        <label for="forgot-email" class="mb-1.5 block text-xs font-medium text-slate-300">
          {{ t('auth.forgotPassword.email') }}
        </label>
        <input
          id="forgot-email"
          v-model="email"
          type="email"
          required
          autocomplete="email"
          class="min-h-11 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 sm:min-h-10"
        />
      </div>
      <p
        v-if="error"
        role="alert"
        class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
      >
        {{ error }}
      </p>
      <button
        type="submit"
        :disabled="submitting"
        class="min-h-11 w-full rounded-lg bg-sky-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-sky-400 disabled:opacity-50 sm:min-h-10"
      >
        {{ submitting ? t('auth.forgotPassword.submitting') : t('auth.forgotPassword.submit') }}
      </button>
    </form>

    <div class="mt-3 text-center">
      <RouterLink
        to="/login"
        class="inline-flex min-h-10 items-center rounded-md px-2 text-xs text-slate-400 transition hover:text-sky-300 sm:min-h-8"
      >
        {{ t('auth.forgotPassword.backToLogin') }}
      </RouterLink>
    </div>
  </AuthShell>
</template>
