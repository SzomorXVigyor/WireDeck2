<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LanguageSwitcher from './LanguageSwitcher.vue'
import ThemeToggle from './ThemeToggle.vue'
import WireDeckLogo from './WireDeckLogo.vue'

const appVersion = __APP_VERSION__
const { t } = useI18n()
</script>

<template>
  <div class="flex min-h-dvh w-full flex-col bg-slate-950 text-slate-100">
    <!-- Normal-flow safe-area utility bar (never overlaps auth card on short viewports or 200% zoom) -->
    <header class="safe-top safe-x shrink-0">
      <div class="flex items-center justify-between gap-3 px-4 pt-3 pb-1 sm:px-6 sm:pt-4">
        <RouterLink
          to="/login"
          class="inline-flex min-h-10 items-center gap-2 rounded-lg pr-2 text-sm font-semibold tracking-tight text-white transition hover:text-sky-300 sm:min-h-8"
          :aria-label="t('auth.login.signInRegion')"
        >
          <WireDeckLogo size="sm" decorative />
          <span>WireDeck</span>
        </RouterLink>

        <div class="flex items-center gap-2">
          <LanguageSwitcher variant="compact" align="right" />
          <ThemeToggle />
        </div>
      </div>
    </header>

    <div class="safe-x safe-bottom flex flex-1 flex-col">
      <main class="flex flex-1 flex-col items-center justify-center px-4 py-6 sm:px-6 sm:py-8">
        <div class="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/90 p-6 shadow-2xl sm:p-7">
          <slot />
        </div>

        <p class="mt-5 text-center font-mono text-[11px] text-slate-500">
          WireDeck {{ appVersion }}
        </p>
      </main>
    </div>
  </div>
</template>
