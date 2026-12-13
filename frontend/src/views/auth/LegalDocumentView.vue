<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { AlertTriangle, ArrowLeft, Download, ExternalLink, FileText, Loader2 } from 'lucide-vue-next'
import LanguageSwitcher from '../../components/LanguageSwitcher.vue'
import ThemeToggle from '../../components/ThemeToggle.vue'
import WireDeckLogo from '../../components/WireDeckLogo.vue'
import { useLegalStore, type LegalDocumentResponse } from '../../stores/legal'

const appVersion = __APP_VERSION__
const { t } = useI18n()
const route = useRoute()
const legal = useLegalStore()

const docKey = computed<'privacy' | 'terms'>(() =>
  route.params.doc === 'terms' ? 'terms' : 'privacy',
)

const loading = ref(true)
const error = ref<string | null>(null)
const docData = ref<LegalDocumentResponse | null>(null)

const fallbackTitle = computed(() =>
  docKey.value === 'terms' ? t('auth.legal.termsOfService') : t('auth.legal.privacyPolicy'),
)
const fallbackSourceUrl = computed(() =>
  docKey.value === 'terms' ? legal.termsOfServiceUrl : legal.privacyPolicyUrl,
)

async function loadDocument() {
  loading.value = true
  error.value = null
  docData.value = null
  await legal.load()
  try {
    docData.value = await legal.fetchDocument(docKey.value)
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('auth.legal.unableToLoadFallback')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadDocument()
})

watch(docKey, () => {
  void loadDocument()
})
</script>

<template>
  <div class="flex min-h-dvh w-full flex-col bg-slate-950 text-slate-100">
    <!-- Top Bar (sticky on sm+ so short mobile landscape viewports keep maximum reading area) -->
    <header class="safe-top safe-x z-10 border-b border-slate-800/80 bg-slate-950/95 backdrop-blur-sm sm:sticky sm:top-0">
      <div class="mx-auto flex max-w-3xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
        <div class="flex min-w-0 flex-1 items-center gap-2.5 sm:gap-3">
          <RouterLink
            to="/login"
            class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-slate-700/80 bg-slate-900/90 px-2.5 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-white sm:h-8"
            :aria-label="t('auth.legal.backToLogin')"
          >
            <ArrowLeft class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span class="hidden sm:inline">{{ t('auth.legal.backToLogin') }}</span>
          </RouterLink>
          <WireDeckLogo size="sm" decorative />
          <div class="min-w-0">
            <h1 class="truncate text-sm font-semibold text-white sm:text-base">
              {{ docData?.title || fallbackTitle }}
            </h1>
            <p class="truncate text-[11px] text-slate-400">{{ t('auth.legal.documentSubtitle') }}</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- Switcher between Terms and Privacy if both are configured -->
          <nav
            v-if="legal.termsOfServiceUrl && legal.privacyPolicyUrl"
            :aria-label="t('auth.legal.documentSwitchAria')"
            class="inline-flex rounded-lg border border-slate-800 bg-slate-900 p-0.5 text-xs"
          >
            <RouterLink
              to="/legal/terms"
              :aria-current="docKey === 'terms' ? 'page' : undefined"
              class="inline-flex min-h-9 items-center rounded-md px-2.5 font-medium transition sm:min-h-7"
              :class="docKey === 'terms' ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-slate-200'"
            >
              {{ t('auth.legal.termsShort') }}
            </RouterLink>
            <RouterLink
              to="/legal/privacy"
              :aria-current="docKey === 'privacy' ? 'page' : undefined"
              class="inline-flex min-h-9 items-center rounded-md px-2.5 font-medium transition sm:min-h-7"
              :class="docKey === 'privacy' ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-slate-200'"
            >
              {{ t('auth.legal.privacyShort') }}
            </RouterLink>
          </nav>

          <a
            v-if="docData?.sourceUrl || fallbackSourceUrl"
            :href="docData?.sourceUrl || fallbackSourceUrl"
            download
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex min-h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300 sm:min-h-8"
          >
            <Download class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span>{{ t('common.actions.download') }}</span>
          </a>

          <LanguageSwitcher variant="compact" align="right" />
          <ThemeToggle />
        </div>
      </div>
    </header>

    <!-- Document Body -->
    <div class="safe-x safe-bottom flex-1">
      <main class="mx-auto max-w-3xl px-4 py-6 sm:px-6 sm:py-8">
        <div
          v-if="loading"
          role="status"
          aria-live="polite"
          class="flex flex-col items-center justify-center rounded-2xl border border-slate-800 bg-slate-900/60 px-6 py-16 text-center"
        >
          <Loader2 class="mb-3 h-7 w-7 animate-spin text-sky-400" aria-hidden="true" />
          <p class="text-sm font-medium text-white">
            {{ t('auth.legal.loadingTitle', { title: fallbackTitle }) }}
          </p>
          <p class="mt-1 text-xs text-slate-400">{{ t('auth.legal.loadingSubtitle') }}</p>
        </div>

        <div
          v-else-if="error"
          role="alert"
          class="space-y-4 rounded-2xl border border-rose-500/30 bg-rose-500/5 p-6"
        >
          <div class="flex items-start gap-3">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-500/15 text-rose-400" aria-hidden="true">
              <AlertTriangle class="h-4 w-4" />
            </div>
            <div class="min-w-0">
              <h2 class="text-sm font-semibold text-white">{{ t('auth.legal.unableToLoadTitle') }}</h2>
              <p class="mt-1 text-xs leading-relaxed text-rose-200">{{ error }}</p>
            </div>
          </div>
          <div v-if="fallbackSourceUrl" class="pt-1">
            <a
              :href="fallbackSourceUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex min-h-10 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-2 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 sm:min-h-9"
            >
              {{ t('auth.legal.openSourceDirectly') }}
              <ExternalLink class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            </a>
          </div>
        </div>

        <article
          v-else-if="docData"
          class="overflow-hidden rounded-2xl border border-slate-800 bg-slate-900/80 shadow-2xl"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-5 py-3 text-xs text-slate-400 sm:px-8">
            <span class="inline-flex min-w-0 items-center gap-1.5 font-medium text-slate-300">
              <FileText class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
              <span class="truncate">{{ docData.title }}</span>
            </span>
            <a
              :href="docData.sourceUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex min-h-9 items-center gap-1 rounded-md px-1.5 font-mono text-xs text-slate-400 transition hover:text-sky-300 sm:min-h-7"
            >
              {{ t('auth.legal.sourceFile') }}
              <ExternalLink class="h-3 w-3 shrink-0" aria-hidden="true" />
            </a>
          </div>

          <div class="px-5 py-6 sm:px-8 sm:py-8">
            <div class="mx-auto max-w-[70ch] whitespace-pre-wrap break-words text-sm leading-7 text-slate-200 sm:text-[15px]">{{ docData.content }}</div>
          </div>
        </article>

        <p class="mt-6 text-center font-mono text-[11px] text-slate-500">
          WireDeck {{ appVersion }}
        </p>
      </main>
    </div>
  </div>
</template>
