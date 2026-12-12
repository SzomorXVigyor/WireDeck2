<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { CheckCircle2 } from 'lucide-vue-next'
import AuthShell from '../../components/AuthShell.vue'
import { useAuthStore } from '../../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const router = useRouter()

async function goToLogin() {
  if (auth.isAuthenticated) {
    await auth.logout()
  }
  await router.push('/login')
}
</script>

<template>
  <AuthShell>
    <div class="space-y-5">
      <div class="flex items-center gap-3">
        <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-500/20 text-emerald-400" aria-hidden="true">
          <CheckCircle2 class="h-5 w-5" />
        </div>
        <div class="min-w-0">
          <h1 class="text-lg font-semibold text-white">{{ t('auth.passwordChanged.title') }}</h1>
          <p class="text-xs text-slate-400">{{ t('auth.passwordChanged.subtitle') }}</p>
        </div>
      </div>

      <p role="status" class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs leading-relaxed text-emerald-200">
        {{ t('auth.passwordChanged.message') }}
      </p>

      <button
        type="button"
        class="min-h-11 w-full rounded-lg bg-sky-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-sky-400 sm:min-h-10"
        @click="goToLogin"
      >
        {{ t('auth.passwordChanged.goToLogin') }}
      </button>
    </div>
  </AuthShell>
</template>
