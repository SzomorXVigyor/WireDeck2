<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  Bell,
  Layers,
  Lock,
  Mail,
  Monitor,
  ShieldCheck,
  Sliders,
} from 'lucide-vue-next'
import LanguageSwitcher from '../../components/LanguageSwitcher.vue'
import ThemeToggle from '../../components/ThemeToggle.vue'
import WireDeckLogo from '../../components/WireDeckLogo.vue'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useLegalStore } from '../../stores/legal'
import type { PublicConfig } from '../../types/iam'

const appVersion = __APP_VERSION__

const { t } = useI18n()
const auth = useAuthStore()
const legal = useLegalStore()
const route = useRoute()
const router = useRouter()

const email = ref('')
const password = ref('')
const error = ref<string | null>(null)
const submitting = ref(false)
const supportEmail = ref('')

const capabilities = computed(() => [
  {
    key: 'wireguard',
    title: t('auth.login.capabilities.wireguardTitle'),
    description: t('auth.login.capabilities.wireguardDesc'),
    icon: ShieldCheck,
    accentClass: 'bg-sky-500/15 text-sky-400',
  },
  {
    key: 'vnc',
    title: t('auth.login.capabilities.vncTitle'),
    description: t('auth.login.capabilities.vncDesc'),
    icon: Monitor,
    accentClass: 'bg-emerald-500/15 text-emerald-400',
  },
  {
    key: 'webview',
    title: t('auth.login.capabilities.webviewTitle'),
    description: t('auth.login.capabilities.webviewDesc'),
    icon: Sliders,
    accentClass: 'bg-sky-500/15 text-sky-400',
  },
  {
    key: 'alarms',
    title: t('auth.login.capabilities.alarmsTitle'),
    description: t('auth.login.capabilities.alarmsDesc'),
    icon: Bell,
    accentClass: 'bg-amber-500/15 text-amber-400',
  },
])

const highlights = computed(() => [
  { key: 'ports', label: t('auth.login.highlights.zeroPorts'), icon: Lock },
  { key: 'isolation', label: t('auth.login.highlights.networkIsolation'), icon: Layers },
  { key: 'health', label: t('auth.login.highlights.healthChecks'), icon: Activity },
])

async function loadPublicConfig() {
  try {
    const res = await apiRequest<PublicConfig>('/api/v1/iam/public-config', {
      skipAuth: true,
    })
    supportEmail.value = (res?.supportEmail || '').trim()
  } catch {
    supportEmail.value = ''
  }
}

onMounted(() => {
  void legal.load()
  void loadPublicConfig()
})

function safeRedirectTarget(): string {
  const raw = route.query.redirect
  if (typeof raw === 'string' && raw.startsWith('/') && !raw.startsWith('//')) {
    return raw
  }
  return '/'
}

async function onSubmit() {
  error.value = null
  submitting.value = true
  try {
    await auth.login(email.value, password.value)
    await router.push(safeRedirectTarget())
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('auth.login.failed')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="grid min-h-dvh w-full grid-cols-1 bg-slate-950 text-slate-100 lg:grid-cols-12">
    <!-- Left Column (Desktop) / Primary View (Mobile): Sign-In -->
    <main
      :aria-label="t('auth.login.signInRegion')"
      class="flex flex-col lg:col-span-5 lg:border-r lg:border-slate-800/90 lg:bg-slate-900/55"
    >
      <div class="safe-top safe-x shrink-0">
        <div class="flex items-center justify-between gap-2 px-4 pt-3 pb-1 sm:px-6 sm:pt-4">
          <LanguageSwitcher variant="compact" align="left" />
          <ThemeToggle />
        </div>
      </div>

      <div class="safe-x safe-bottom flex flex-1 flex-col justify-center">
        <div class="px-4 py-6 sm:px-8 sm:py-8 lg:px-10 xl:px-14">
          <div class="mx-auto w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/90 p-6 shadow-2xl sm:p-7 lg:rounded-none lg:border-0 lg:bg-transparent lg:p-0 lg:shadow-none">
            <div class="mb-6 flex items-center gap-3">
              <WireDeckLogo size="lg" decorative />
              <div class="min-w-0">
                <h1 class="text-lg font-semibold tracking-tight text-white">WireDeck</h1>
                <p class="text-xs text-slate-400">{{ t('auth.login.subtitle') }}</p>
              </div>
            </div>

            <form class="space-y-4" @submit.prevent="onSubmit">
              <div>
                <label for="login-email" class="mb-1.5 block text-xs font-medium text-slate-300">
                  {{ t('auth.login.email') }}
                </label>
                <input
                  id="login-email"
                  v-model="email"
                  type="email"
                  required
                  autocomplete="email"
                  class="min-h-11 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500 focus:border-sky-500 sm:min-h-10"
                />
              </div>
              <div>
                <label for="login-password" class="mb-1.5 block text-xs font-medium text-slate-300">
                  {{ t('auth.login.password') }}
                </label>
                <input
                  id="login-password"
                  v-model="password"
                  type="password"
                  required
                  autocomplete="current-password"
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
                {{ submitting ? t('auth.login.submitting') : t('auth.login.submit') }}
              </button>
            </form>

            <div class="mt-3 text-center">
              <RouterLink
                to="/forgot-password"
                class="inline-flex min-h-10 items-center rounded-md px-2 text-xs text-slate-400 transition hover:text-sky-300 sm:min-h-8"
              >
                {{ t('auth.login.forgotPassword') }}
              </RouterLink>
            </div>

            <!-- Mobile & Tablet Support Contact (surfaces supportEmail below < lg) -->
            <div
              v-if="supportEmail"
              class="mt-4 flex items-center justify-between gap-3 border-t border-slate-800/80 pt-4 lg:hidden"
            >
              <div class="min-w-0">
                <p class="text-xs font-medium text-slate-300">{{ t('auth.login.supportPrompt') }}</p>
                <p class="mt-0.5 truncate font-mono text-[11px] text-slate-400">{{ supportEmail }}</p>
              </div>
              <a
                :href="`mailto:${supportEmail}`"
                class="inline-flex min-h-10 shrink-0 items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-300 transition hover:bg-sky-500/25 sm:min-h-8"
              >
                <Mail class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                {{ t('auth.login.contactUs') }}
              </a>
            </div>

            <div
              v-if="legal.hasLegalDocs"
              class="mt-3 flex flex-wrap items-center justify-center gap-x-2 gap-y-1 text-xs text-slate-500"
            >
              <a
                v-if="legal.termsLinkHref"
                :href="legal.termsLinkHref"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex min-h-10 items-center rounded-md px-1.5 transition hover:text-sky-300 sm:min-h-7"
              >
                {{ t('auth.login.termsOfService') }}
              </a>
              <span v-if="legal.termsLinkHref && legal.privacyLinkHref" aria-hidden="true">/</span>
              <a
                v-if="legal.privacyLinkHref"
                :href="legal.privacyLinkHref"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex min-h-10 items-center rounded-md px-1.5 transition hover:text-sky-300 sm:min-h-7"
              >
                {{ t('auth.login.privacyPolicy') }}
              </a>
            </div>

            <p class="mt-4 border-t border-slate-800/70 pt-3 text-center font-mono text-[11px] text-slate-500">
              WireDeck {{ appVersion }}
            </p>
          </div>
        </div>
      </div>
    </main>

    <!-- Right Column (Desktop Only): Platform Overview & Support Contact -->
    <aside
      :aria-label="t('auth.login.platformOverviewRegion')"
      class="login-landing-bg safe-top safe-bottom safe-x relative hidden flex-col justify-center overflow-hidden lg:col-span-7 lg:flex"
    >
      <div class="relative z-10 mx-auto w-full max-w-2xl space-y-6 px-12 py-12 xl:space-y-8 xl:px-16">
        <div class="space-y-3">
          <div class="inline-flex items-center gap-2 rounded-full border border-sky-500/30 bg-sky-500/10 px-3 py-1 text-[11px] font-medium tracking-wide text-sky-300">
            <span class="h-1.5 w-1.5 rounded-full bg-sky-400" aria-hidden="true" />
            {{ t('auth.login.badge') }}
          </div>

          <h2 class="text-2xl font-semibold tracking-tight text-white sm:text-3xl xl:text-4xl">
            {{ t('auth.login.heroTitle') }}
          </h2>

          <p class="max-w-xl text-sm leading-relaxed text-slate-400 sm:text-base">
            {{ t('auth.login.heroDescription') }}
          </p>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 sm:gap-3.5">
          <div
            v-for="item in capabilities"
            :key="item.key"
            class="rounded-xl border border-slate-800/90 bg-slate-900/65 p-4"
          >
            <div class="flex items-start gap-3">
              <div
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
                :class="item.accentClass"
                aria-hidden="true"
              >
                <component :is="item.icon" class="h-4 w-4" />
              </div>
              <div class="min-w-0">
                <h3 class="text-sm font-semibold text-white">{{ item.title }}</h3>
                <p class="mt-1 text-xs leading-relaxed text-slate-400">{{ item.description }}</p>
              </div>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-x-5 gap-y-2.5 border-t border-slate-800/80 pt-5 text-xs text-slate-400">
          <div
            v-for="hl in highlights"
            :key="hl.key"
            class="inline-flex items-center gap-2"
          >
            <component :is="hl.icon" class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
            <span>{{ hl.label }}</span>
          </div>
        </div>

        <div
          v-if="supportEmail"
          class="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-slate-800/90 bg-slate-900/75 px-4 py-3.5"
        >
          <div class="min-w-0">
            <p class="text-xs font-medium text-slate-300">{{ t('auth.login.supportPrompt') }}</p>
            <p class="mt-0.5 truncate font-mono text-xs text-slate-400">
              {{ supportEmail }}
            </p>
          </div>
          <a
            :href="`mailto:${supportEmail}`"
            class="inline-flex h-9 shrink-0 items-center gap-2 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500/25"
          >
            <Mail class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            {{ t('auth.login.contactUs') }}
          </a>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.login-landing-bg {
  background-image:
    radial-gradient(circle at 85% 18%, rgba(14, 165, 233, 0.14), transparent 46%),
    radial-gradient(circle at 18% 88%, rgba(16, 185, 129, 0.08), transparent 42%),
    linear-gradient(to right, rgba(148, 163, 184, 0.06) 1px, transparent 1px),
    linear-gradient(to bottom, rgba(148, 163, 184, 0.06) 1px, transparent 1px);
  background-size: 100% 100%, 100% 100%, 32px 32px, 32px 32px;
}
</style>
