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
import { useViewPrefs, type ViewLayout } from '../../composables/useViewPrefs'

const { t } = useI18n()
const theme = useThemeStore()
const localeStore = useLocaleStore()
const legal = useLegalStore()
const { viewLayout, setViewLayout, hideSubSites, setHideSubSites } = useViewPrefs()
const appVersion = __APP_VERSION__

const systemLabel = computed(() =>
  theme.systemPrefersDark ? t('nav.preferences.themeDark') : t('nav.preferences.themeLight'),
)
const themeOptions = computed<SelectOption<ThemeMode>[]>(() => [
  { value: 'system', label: t('nav.preferences.themeSystem', { resolved: systemLabel.value }) },
  { value: 'light', label: t('nav.preferences.themeLight') },
  { value: 'dark', label: t('nav.preferences.themeDark') },
])

const layoutOptions = computed<SelectOption<ViewLayout>[]>(() => [
  { value: 'list', label: t('nav.preferences.layoutList') },
  { value: 'cards', label: t('nav.preferences.layoutCards') },
])

const subSitesOptions = computed<SelectOption<'show' | 'hide'>[]>(() => [
  { value: 'show', label: t('nav.preferences.subSitesShow') },
  { value: 'hide', label: t('nav.preferences.subSitesHide') },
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
    <div class="wd-page-head">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ t('nav.preferences.title') }}
        </h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('nav.preferences.subtitle') }}
        </p>
      </div>
    </div>

    <!-- Color Theme -->
    <section class="wd-panel p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
        <div class="min-w-0 flex-1">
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
          trigger-class="min-h-[44px] sm:min-h-[36px]"
          class="w-full shrink-0 sm:w-52"
          @change="onThemeChange"
        />
      </div>
    </section>

    <!-- Sites, Overview and VNC layout -->
    <section class="wd-panel p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
        <div class="min-w-0 flex-1">
          <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.layoutTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">{{ t('nav.preferences.layoutDesc') }}</p>
        </div>

        <CustomSelect
          :model-value="viewLayout"
          :options="layoutOptions"
          :aria-label="t('nav.preferences.layoutTitle')"
          trigger-class="min-h-[44px] sm:min-h-[36px]"
          class="w-full shrink-0 sm:w-52"
          @change="setViewLayout"
        />
      </div>
    </section>

    <!-- Sub-sites in the site lists -->
    <section class="wd-panel p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
        <div class="min-w-0 flex-1">
          <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.subSitesTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">{{ t('nav.preferences.subSitesDesc') }}</p>
        </div>

        <CustomSelect
          :model-value="hideSubSites ? 'hide' : 'show'"
          :options="subSitesOptions"
          :aria-label="t('nav.preferences.subSitesTitle')"
          trigger-class="min-h-[44px] sm:min-h-[36px]"
          class="w-full shrink-0 sm:w-52"
          @change="(v) => setHideSubSites(v === 'hide')"
        />
      </div>
    </section>

    <!-- Language -->
    <section class="wd-panel p-4 sm:p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
        <div class="min-w-0 flex-1">
          <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.languageTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('nav.preferences.languageDesc') }}
            <span class="font-medium text-slate-200">{{ localeStore.activeDefinition.nativeLabel }}</span>.
          </p>
        </div>

        <LanguageSwitcher variant="select" />
      </div>
    </section>

    <!-- Legal Documents -->
    <section
      v-if="legal.hasLegalDocs"
      class="wd-panel p-4 sm:p-5"
    >
      <div class="flex items-center gap-2">
        <FileText class="h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
        <h2 class="text-sm font-semibold text-white">{{ t('nav.preferences.legalTitle') }}</h2>
      </div>
      <p class="mt-1 text-xs text-slate-400">
        {{ t('nav.preferences.legalDesc') }}
      </p>
      <div class="mt-3.5 flex flex-wrap gap-2.5">
        <a
          v-if="legal.termsLinkHref"
          :href="legal.termsLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex min-h-[44px] items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300 sm:h-9 sm:min-h-0"
        >
          {{ t('nav.preferences.termsOfService') }}
          <ExternalLink class="h-3.5 w-3.5 shrink-0 text-slate-400" aria-hidden="true" />
        </a>
        <a
          v-if="legal.privacyLinkHref"
          :href="legal.privacyLinkHref"
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex min-h-[44px] items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-950/70 px-3 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300 sm:h-9 sm:min-h-0"
        >
          {{ t('nav.preferences.privacyPolicy') }}
          <ExternalLink class="h-3.5 w-3.5 shrink-0 text-slate-400" aria-hidden="true" />
        </a>
      </div>
    </section>

    <!-- About / Version -->
    <section class="wd-panel p-4 sm:p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex min-w-0 items-center gap-3">
          <WireDeckLogo size="md" class="shrink-0" />
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-white">WireDeck</h2>
            <p class="truncate text-xs text-slate-400">{{ t('common.brandTagline') }}</p>
          </div>
        </div>
        <div class="shrink-0 font-mono text-xs text-slate-200">
          {{ appVersion }}
        </div>
      </div>
    </section>
  </div>
</template>
