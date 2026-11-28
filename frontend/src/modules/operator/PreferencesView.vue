<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { ExternalLink, FileText } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import WireDeckLogo from '../../components/WireDeckLogo.vue'
import { useThemeStore, type ThemeMode } from '../../stores/theme'
import { useLegalStore } from '../../stores/legal'

const theme = useThemeStore()
const legal = useLegalStore()
const appVersion = __APP_VERSION__

const systemLabel = computed(() => (theme.systemPrefersDark ? 'Dark' : 'Light'))
const themeOptions = computed<SelectOption<ThemeMode>[]>(() => [
  { value: 'system', label: `System (${systemLabel.value})` },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
])

function onThemeChange(val: ThemeMode) {
  theme.setMode(val)
}

onMounted(() => {
  void legal.load()
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">Preferences</h1>
      <p class="mt-0.5 text-xs text-slate-400">Personalize your WireDeck workspace settings.</p>
    </div>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 class="text-sm font-semibold text-white">Color Theme</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            Choose how WireDeck looks on this device. Active:
            <span class="font-medium text-slate-200">{{ theme.resolvedTheme === 'dark' ? 'Dark' : 'Light' }}</span>.
          </p>
        </div>

        <CustomSelect
          :model-value="theme.mode"
          :options="themeOptions"
          aria-label="Color theme"
          class="w-full sm:w-48"
          @change="onThemeChange"
        />
      </div>
    </section>

    <section
      v-if="legal.hasLegalDocs"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5"
    >
      <div class="flex items-center gap-2">
        <FileText class="h-4 w-4 text-sky-400" />
        <h2 class="text-sm font-semibold text-white">Legal Documents</h2>
      </div>
      <p class="mt-0.5 text-xs text-slate-400">
        Review the terms and privacy notice applicable to this WireDeck service.
      </p>
      <div class="mt-3.5 flex flex-wrap gap-2.5">
        <a
          v-if="legal.termsLinkHref"
          :href="legal.termsLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 py-2 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300"
        >
          Terms of Service
          <ExternalLink class="h-3.5 w-3.5 text-slate-400" />
        </a>
        <a
          v-if="legal.privacyLinkHref"
          :href="legal.privacyLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 py-2 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300"
        >
          Privacy Policy
          <ExternalLink class="h-3.5 w-3.5 text-slate-400" />
        </a>
      </div>
    </section>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="flex items-center justify-between gap-4">
        <div class="flex items-center gap-3">
          <WireDeckLogo size="md" />
          <div>
            <h2 class="text-sm font-semibold text-white">WireDeck</h2>
            <p class="text-xs text-slate-400">Industrial Site Control Plane</p>
          </div>
        </div>
        <div class="shrink-0 font-mono text-xs text-slate-200">
          {{ appVersion }}
        </div>
      </div>
    </section>
  </div>
</template>
