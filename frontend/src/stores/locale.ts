import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import {
  DEFAULT_LOCALE,
  SUPPORTED_LOCALES,
  detectBrowserLocale,
  ensureLocaleLoaded,
  getLocaleDefinition,
  i18n,
  isSupportedLocale,
  type LocaleDefinition,
  type LocaleMode,
  type SupportedLocale,
} from '../locales'

export type { LocaleDefinition, LocaleMode, SupportedLocale }

const STORAGE_KEY = 'wd2_locale'

function readStoredMode(): LocaleMode {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (raw === 'system' || isSupportedLocale(raw)) return raw
  } catch {
    // ignore storage errors
  }
  return 'system'
}

export const useLocaleStore = defineStore('locale', () => {
  const mode = ref<LocaleMode>(readStoredMode())
  const browserLocale = ref<SupportedLocale>(detectBrowserLocale())

  const resolvedLocale = computed<SupportedLocale>(() => {
    if (mode.value === 'system') {
      return browserLocale.value
    }
    return mode.value
  })

  const activeDefinition = computed<LocaleDefinition>(() =>
    getLocaleDefinition(resolvedLocale.value),
  )

  const browserDefinition = computed<LocaleDefinition>(() =>
    getLocaleDefinition(browserLocale.value),
  )

  const intlLocale = computed<string>(() => activeDefinition.value.intlLocale)

  function syncDom() {
    if (typeof document === 'undefined') return
    document.documentElement.lang = resolvedLocale.value
    document.title = i18n.global.t('common.appTitle')
  }

  async function applyResolvedLocale() {
    const target = resolvedLocale.value
    try {
      await ensureLocaleLoaded(target)
      i18n.global.locale.value = target
    } catch {
      i18n.global.locale.value = DEFAULT_LOCALE
    }
    syncDom()
  }

  async function setMode(next: LocaleMode) {
    mode.value = next
    try {
      window.localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // ignore storage errors
    }
    await applyResolvedLocale()
  }

  let initialized = false
  async function init() {
    if (initialized) return
    initialized = true
    browserLocale.value = detectBrowserLocale()
    await applyResolvedLocale()
    if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
      window.addEventListener('languagechange', () => {
        browserLocale.value = detectBrowserLocale()
        if (mode.value === 'system') {
          void applyResolvedLocale()
        }
      })
    }
  }

  return {
    mode,
    browserLocale,
    resolvedLocale,
    activeDefinition,
    browserDefinition,
    intlLocale,
    supportedLocales: SUPPORTED_LOCALES,
    setMode,
    init,
  }
})
