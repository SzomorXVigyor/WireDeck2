import { createI18n } from 'vue-i18n'
import enCommon from './en/common.json'
import enAuth from './en/auth.json'
import enNav from './en/nav.json'
import enOperator from './en/operator.json'
import enSiteAdmin from './en/siteAdmin.json'
import enPlatformAdmin from './en/platformAdmin.json'

export type SupportedLocale = 'en' | 'hu'
export type LocaleMode = 'system' | SupportedLocale

export interface LocaleDefinition {
  code: SupportedLocale
  nativeLabel: string
  shortLabel: string
  intlLocale: string
}

export const DEFAULT_LOCALE: SupportedLocale = 'en'

export const SUPPORTED_LOCALES: readonly LocaleDefinition[] = [
  { code: 'en', nativeLabel: 'English', shortLabel: 'EN', intlLocale: 'en-US' },
  { code: 'hu', nativeLabel: 'Magyar', shortLabel: 'HU', intlLocale: 'hu-HU' },
] as const

export const enMessages = {
  common: enCommon,
  auth: enAuth,
  nav: enNav,
  operator: enOperator,
  siteAdmin: enSiteAdmin,
  platformAdmin: enPlatformAdmin,
}

export type MessageSchema = typeof enMessages

export function isSupportedLocale(code: unknown): code is SupportedLocale {
  return typeof code === 'string' && SUPPORTED_LOCALES.some((l) => l.code === code)
}

export function getLocaleDefinition(code: SupportedLocale): LocaleDefinition {
  return SUPPORTED_LOCALES.find((l) => l.code === code) ?? SUPPORTED_LOCALES[0]
}

export function detectBrowserLocale(): SupportedLocale {
  if (typeof navigator === 'undefined') return DEFAULT_LOCALE
  const candidates: string[] = []
  if (Array.isArray(navigator.languages)) {
    candidates.push(...navigator.languages)
  }
  if (navigator.language) {
    candidates.push(navigator.language)
  }
  for (const raw of candidates) {
    const base = raw.trim().toLowerCase().split(/[-_]/)[0]
    if (isSupportedLocale(base)) {
      return base
    }
  }
  return DEFAULT_LOCALE
}

export const i18n = createI18n<[MessageSchema], SupportedLocale, false>({
  legacy: false,
  locale: DEFAULT_LOCALE,
  fallbackLocale: DEFAULT_LOCALE,
  messages: {
    en: enMessages,
  } as Record<SupportedLocale, MessageSchema>,
})

const loadedLocales = new Set<SupportedLocale>(['en'])
const inflightLoads = new Map<SupportedLocale, Promise<void>>()

async function loadLocaleMessages(code: SupportedLocale): Promise<MessageSchema> {
  if (code === 'hu') {
    const [common, auth, nav, operator, siteAdmin, platformAdmin] = await Promise.all([
      import('./hu/common.json'),
      import('./hu/auth.json'),
      import('./hu/nav.json'),
      import('./hu/operator.json'),
      import('./hu/siteAdmin.json'),
      import('./hu/platformAdmin.json'),
    ])
    return {
      common: common.default,
      auth: auth.default,
      nav: nav.default,
      operator: operator.default,
      siteAdmin: siteAdmin.default,
      platformAdmin: platformAdmin.default,
    }
  }
  return enMessages
}

export async function ensureLocaleLoaded(code: SupportedLocale): Promise<void> {
  if (loadedLocales.has(code)) return
  let pending = inflightLoads.get(code)
  if (!pending) {
    pending = loadLocaleMessages(code)
      .then((messages) => {
        i18n.global.setLocaleMessage(code, messages)
        loadedLocales.add(code)
      })
      .finally(() => {
        inflightLoads.delete(code)
      })
    inflightLoads.set(code, pending)
  }
  await pending
}

export function getActiveLocale(): SupportedLocale {
  const cur = i18n.global.locale.value
  return isSupportedLocale(cur) ? cur : DEFAULT_LOCALE
}

export function getActiveIntlLocale(): string {
  return getLocaleDefinition(getActiveLocale()).intlLocale
}

export function globalT(key: string, params?: Record<string, string | number>): string {
  return params ? i18n.global.t(key, params) : i18n.global.t(key)
}
