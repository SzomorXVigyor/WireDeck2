<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { AlertTriangle, Download, ExternalLink, FileText, Loader2 } from 'lucide-vue-next'
import LanguageSwitcher from '../../components/LanguageSwitcher.vue'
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
  <div class="safe-top safe-bottom min-h-dvh bg-slate-950 text-slate-100">
    <!-- Top Bar -->
    <header class="sticky top-0 z-10 border-b border-slate-800/80 bg-slate-950/90 backdrop-blur-sm">
      <div class="mx-auto flex max-w-4xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
        <div class="flex items-center gap-3">
          <LanguageSwitcher variant="compact" align="left" />
          <WireDeckLogo size="sm" />
          <div class="min-w-0">
            <h1 class="truncate text-sm font-semibold text-white sm:text-base">
              {{ docData?.title || fallbackTitle }}
            </h1>
            <p class="text-[11px] text-slate-400">{{ t('auth.legal.documentSubtitle') }}</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- Switcher between Terms and Privacy if both are configured -->
          <div
            v-if="legal.termsOfServiceUrl && legal.privacyPolicyUrl"
            class="inline-flex rounded-lg border border-slate-800 bg-slate-900 p-0.5 text-xs"
          >
            <RouterLink
              to="/legal/terms"
              class="rounded-md px-2.5 py-1 font-medium transition"
              :class="docKey === 'terms' ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-slate-200'"
            >
              {{ t('auth.legal.termsShort') }}
            </RouterLink>
            <RouterLink
              to="/legal/privacy"
              class="rounded-md px-2.5 py-1 font-medium transition"
              :class="docKey === 'privacy' ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-slate-200'"
            >
              {{ t('auth.legal.privacyShort') }}
            </RouterLink>
          </div>

          <a
            v-if="docData?.sourceUrl || fallbackSourceUrl"
            :href="docData?.sourceUrl || fallbackSourceUrl"
            download
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-sky-300"
          >
            <Download class="h-3.5 w-3.5" />
            {{ t('common.actions.download') }}
          </a>
        </div>
      </div>
    </header>

    <!-- Document Body -->
    <main class="mx-auto max-w-4xl px-4 py-6 sm:px-6 sm:py-8">
      <div
        v-if="loading"
        class="flex flex-col items-center justify-center rounded-2xl border border-slate-800 bg-slate-900/60 px-6 py-16 text-center"
      >
        <Loader2 class="mb-3 h-7 w-7 animate-spin text-sky-400" />
        <p class="text-sm font-medium text-white">
          {{ t('auth.legal.loadingTitle', { title: fallbackTitle }) }}
        </p>
        <p class="mt-1 text-xs text-slate-400">{{ t('auth.legal.loadingSubtitle') }}</p>
      </div>

      <div
        v-else-if="error"
        class="space-y-4 rounded-2xl border border-rose-500/30 bg-rose-500/5 p-6"
      >
        <div class="flex items-start gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-500/15 text-rose-400">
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
            class="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-2 text-xs font-semibold text-slate-950 transition hover:bg-sky-400"
          >
            {{ t('auth.legal.openSourceDirectly') }}
            <ExternalLink class="h-3.5 w-3.5" />
          </a>
        </div>
      </div>

      <article
        v-else-if="docData"
        class="overflow-hidden rounded-2xl border border-slate-800 bg-slate-900/80 shadow-2xl"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-5 py-3 text-xs text-slate-400 sm:px-7">
          <span class="inline-flex items-center gap-1.5 font-medium text-slate-300">
            <FileText class="h-3.5 w-3.5 text-sky-400" />
            {{ docData.title }}
          </span>
          <a
            :href="docData.sourceUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1 font-mono text-[11px] text-slate-400 transition hover:text-sky-300"
          >
            {{ t('auth.legal.sourceFile') }}
            <ExternalLink class="h-3 w-3" />
          </a>
        </div>

        <div class="overflow-x-auto px-5 py-6 sm:px-8 sm:py-7">
          <pre class="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-slate-200 sm:text-[13px]">{{ docData.content }}</pre>
        </div>
      </article>

      <p class="mt-6 text-center font-mono text-[10px] text-slate-500">
        WireDeck {{ appVersion }}
      </p>
    </main>
  </div>
</template>
