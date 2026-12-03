<script setup lang="ts">
import { onMounted, ref } from 'vue'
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
import WireDeckLogo from '../../components/WireDeckLogo.vue'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useLegalStore } from '../../stores/legal'
import type { PublicConfig } from '../../types/iam'

const appVersion = __APP_VERSION__

const auth = useAuthStore()
const legal = useLegalStore()
const route = useRoute()
const router = useRouter()

const email = ref('')
const password = ref('')
const error = ref<string | null>(null)
const submitting = ref(false)
const supportEmail = ref('')

const capabilities = [
  {
    title: 'Secured by WireGuard',
    description: 'Isolated tunnel runners and managed VPN servers keep field networks off the public internet.',
    icon: ShieldCheck,
    accentClass: 'bg-sky-500/15 text-sky-400',
  },
  {
    title: 'Browser VNC Consoles',
    description: 'Open remote HMI and workstation desktops directly in the browser.',
    icon: Monitor,
    accentClass: 'bg-emerald-500/15 text-emerald-400',
  },
  {
    title: 'Live Registers & History',
    description: 'Monitor Modbus dashboards, trigger register controls, and inspect time-series sensor trends.',
    icon: Sliders,
    accentClass: 'bg-sky-500/15 text-sky-400',
  },
  {
    title: 'Alerts & Notifications',
    description: 'Set up alerts for register value changes with email notifications.',
    icon: Bell,
    accentClass: 'bg-amber-500/15 text-amber-400',
  },
] as const

const highlights = [
  { label: 'Zero inbound field ports', icon: Lock },
  { label: 'Per-site network isolation', icon: Layers },
  { label: 'Live tunnel health checks', icon: Activity },
] as const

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
    error.value = err instanceof Error ? err.message : 'Login failed'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="safe-top safe-bottom grid min-h-dvh grid-cols-1 bg-slate-950 text-slate-100 lg:grid-cols-12">
    <!-- Left Column (Desktop) / Primary Top Section (Mobile): Sign-In -->
    <section
      aria-label="Sign in"
      class="flex flex-col justify-center px-4 py-8 sm:px-8 sm:py-10 lg:col-span-5 lg:border-r lg:border-slate-800/90 lg:bg-slate-900/55 lg:px-10 xl:px-14"
    >
      <div class="mx-auto w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/90 p-6 shadow-2xl sm:p-7 lg:rounded-none lg:border-0 lg:bg-transparent lg:p-0 lg:shadow-none">
        <div class="mb-6 flex items-center gap-3">
          <WireDeckLogo size="lg" />
          <div>
            <h1 class="text-lg font-semibold tracking-tight text-white">WireDeck</h1>
            <p class="text-xs text-slate-400">Sign in to your control plane</p>
          </div>
        </div>

        <form class="space-y-4" @submit.prevent="onSubmit">
          <div>
            <label for="login-email" class="mb-1.5 block text-xs font-medium text-slate-300">Email</label>
            <input
              id="login-email"
              v-model="email"
              type="email"
              required
              autocomplete="email"
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500 focus:border-sky-500 focus:outline-none"
            />
          </div>
          <div>
            <label for="login-password" class="mb-1.5 block text-xs font-medium text-slate-300">Password</label>
            <input
              id="login-password"
              v-model="password"
              type="password"
              required
              autocomplete="current-password"
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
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
            class="w-full rounded-lg bg-sky-500 py-2.5 text-sm font-medium text-slate-950 transition hover:bg-sky-400 disabled:opacity-50"
          >
            {{ submitting ? 'Signing in...' : 'Sign In' }}
          </button>
        </form>

        <div class="mt-4 text-center">
          <RouterLink to="/forgot-password" class="text-xs text-slate-400 transition hover:text-sky-300">
            Forgot your password?
          </RouterLink>
        </div>

        <div
          v-if="legal.hasLegalDocs"
          class="mt-5 flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-[11px] text-slate-500"
        >
          <a
            v-if="legal.termsLinkHref"
            :href="legal.termsLinkHref"
            target="_blank"
            rel="noopener noreferrer"
            class="transition hover:text-sky-300"
          >
            Terms of Service
          </a>
          <span v-if="legal.termsLinkHref && legal.privacyLinkHref" aria-hidden="true">/</span>
          <a
            v-if="legal.privacyLinkHref"
            :href="legal.privacyLinkHref"
            target="_blank"
            rel="noopener noreferrer"
            class="transition hover:text-sky-300"
          >
            Privacy Policy
          </a>
        </div>

        <p class="mt-5 border-t border-slate-800/70 pt-3 text-center font-mono text-[10px] text-slate-500">
          WireDeck {{ appVersion }}
        </p>
      </div>
    </section>

    <!-- Right Column (Desktop Only): Platform Overview & Support Contact -->
    <section
      aria-label="Platform overview"
      class="login-landing-bg relative hidden flex-col justify-center overflow-hidden px-12 py-14 lg:col-span-7 lg:flex xl:px-16"
    >
      <div class="relative z-10 mx-auto w-full max-w-2xl space-y-6 sm:space-y-8">
        <div class="space-y-3">
          <div class="inline-flex items-center gap-2 rounded-full border border-sky-500/30 bg-sky-500/10 px-3 py-1 text-[11px] font-medium tracking-wide text-sky-300">
            <span class="h-1.5 w-1.5 rounded-full bg-sky-400" />
            Industrial Remote Access Platform
          </div>

          <h2 class="text-2xl font-semibold tracking-tight text-white sm:text-3xl xl:text-4xl">
            Secure access to all your remote sites.
          </h2>

          <p class="max-w-xl text-sm leading-relaxed text-slate-400 sm:text-base">
            Connect to field PLCs, HMIs, and remote site networks through isolated network tunnels from one unified control plane.
          </p>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 sm:gap-3.5">
          <div
            v-for="item in capabilities"
            :key="item.title"
            class="rounded-xl border border-slate-800/90 bg-slate-900/65 p-4 backdrop-blur-xs"
          >
            <div class="flex items-start gap-3">
              <div
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
                :class="item.accentClass"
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
            :key="hl.label"
            class="inline-flex items-center gap-2"
          >
            <component :is="hl.icon" class="h-3.5 w-3.5 shrink-0 text-sky-400" />
            <span>{{ hl.label }}</span>
          </div>
        </div>

        <div
          v-if="supportEmail"
          class="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-slate-800/90 bg-slate-900/75 px-4 py-3.5 backdrop-blur-xs"
        >
          <div class="min-w-0">
            <p class="text-xs font-medium text-slate-300">Need help or site access?</p>
            <p class="mt-0.5 truncate font-mono text-xs text-slate-400">
              {{ supportEmail }}
            </p>
          </div>
          <a
            :href="`mailto:${supportEmail}`"
            class="inline-flex h-9 shrink-0 items-center gap-2 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500/25"
          >
            <Mail class="h-3.5 w-3.5 shrink-0" />
            Contact Us
          </a>
        </div>
      </div>
    </section>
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
