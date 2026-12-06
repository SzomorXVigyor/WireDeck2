<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { ExternalLink, FileText } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import LanguageSwitcher from '../../components/LanguageSwitcher.vue'
import WireDeckLogo from '../../components/WireDeckLogo.vue'
import { useThemeStore, type ThemeMode } from '../../stores/theme'
import { useLocaleStore } from '../../stores/locale'
import { useLegalStore } from '../../stores/legal'

const { t } = useI18n()
const theme = useThemeStore()
const localeStore = useLocaleStore()
const legal = useLegalStore()
const appVersion = __APP_VERSION__

const systemLabel = computed(() =>
  theme.systemPrefersDark ? t('nav.preferences.themeDark') : t('nav.preferences.themeLight'),
)
const themeOptions = computed<SelectOption<ThemeMode>[]>(() => [
  { value: 'system', label: t('nav.preferences.themeSystem', { resolved: systemLabel.value }) },
  { value: 'light', label: t('nav.preferences.themeLight') },
  { value: 'dark', label: t('nav.preferences.themeDark') },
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
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">
        {{ t('nav.preferences.title') }}
      </h1>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('nav.preferences.subtitle') }}
      </p>
    </div>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.colorTheme') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('nav.preferences.colorThemeDesc') }}
            <span class="font-medium text-slate-200">
              {{ theme.resolvedTheme === 'dark' ? t('nav.preferences.themeDark') : t('nav.preferences.themeLight') }}
            </span>.
          </p>
        </div>

        <CustomSelect
          :model-value="theme.mode"
          :options="themeOptions"
          :aria-label="t('nav.preferences.colorThemeAria')"
          class="w-full sm:w-48"
          @change="onThemeChange"
        />
      </div>
    </section>

    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.languageTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('nav.preferences.languageDesc') }}
            <span class="font-medium text-slate-200">{{ localeStore.activeDefinition.nativeLabel }}</span>.
          </p>
        </div>

        <LanguageSwitcher variant="select" />
      </div>
    </section>

    <section
      v-if="legal.hasLegalDocs"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5"
    >
      <div class="flex items-center gap-2">
        <FileText class="h-4 w-4 text-sky-400" />
        <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.legalTitle') }}</h2>
      </div>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('nav.preferences.legalDesc') }}
      </p>
      <div class="mt-3.5 flex flex-wrap gap-2.5">
        <a
          v-if="legal.termsLinkHref"
          :href="legal.termsLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 py-2 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300"
        >
          {{ t('nav.preferences.termsOfService') }}
          <ExternalLink class="h-3.5 w-3.5 text-slate-400" />
        </a>
        <a
          v-if="legal.privacyLinkHref"
          :href="legal.privacyLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 py-2 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300"
        >
          {{ t('nav.preferences.privacyPolicy') }}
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
            <p class="text-xs text-slate-400">{{ t('common.brandTagline') }}</p>
          </div>
        </div>
        <div class="shrink-0 font-mono text-xs text-slate-200">
          {{ appVersion }}
        </div>
      </div>
    </section>
  </div>
</template>
