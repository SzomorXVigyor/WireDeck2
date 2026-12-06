<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Download, FileCode2, X } from 'lucide-vue-next'
import type { VpnPeerConfigDownload } from '../types/iam'
import { useToastStore } from '../stores/toast'
import { copyToClipboard } from '../utils/clipboard'

const props = defineProps<{
  config: VpnPeerConfigDownload | null
}>()

const emit = defineEmits<{
  close: []
}>()

const toast = useToastStore()
const { t } = useI18n()
const copied = ref(false)

async function copyConfig() {
  if (!props.config) return
  if (!(await copyToClipboard(props.config.content))) {
    toast.error(t('siteAdmin.vpnConfigModal.copyError'))
    return
  }
  copied.value = true
  window.setTimeout(() => {
    copied.value = false
  }, 1800)
}

function downloadConfig() {
  if (!props.config) return
  const blob = new Blob([props.config.content], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = props.config.filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}
</script>

<template>
  <Teleport to="body">
    <div
      v-if="config"
      class="fixed inset-0 z-[60] flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <div class="flex max-h-[90dvh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl">
        <div class="flex items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div class="flex min-w-0 items-center gap-2.5">
            <FileCode2 class="h-4 w-4 shrink-0 text-indigo-400" />
            <div class="min-w-0">
              <h2 class="truncate text-sm font-semibold text-white">{{ config.peerName }}</h2>
              <p class="truncate font-mono text-[11px] text-slate-400">
                {{ config.filename }} |
                {{
                  config.format === 'mikrotik_rsc'
                    ? t('siteAdmin.vpnConfigModal.formatMikrotik')
                    : t('siteAdmin.vpnConfigModal.formatWireguard')
                }}
              </p>
            </div>
          </div>
          <button
            type="button"
            :aria-label="t('siteAdmin.vpnConfigModal.closeAria')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="flex-1 overflow-y-auto p-5">
          <pre class="overflow-x-auto whitespace-pre rounded-xl border border-slate-800 bg-slate-950 p-4 font-mono text-xs leading-relaxed text-slate-200">{{ config.content }}</pre>
        </div>

        <div class="flex flex-col-reverse gap-2 border-t border-slate-800 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-end sm:px-5">
          <button
            type="button"
            class="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:w-auto"
            @click="copyConfig"
          >
            <Check v-if="copied" class="h-3.5 w-3.5 text-emerald-400" />
            <Copy v-else class="h-3.5 w-3.5" />
            {{ copied ? t('siteAdmin.vpnConfigModal.copied') : t('siteAdmin.vpnConfigModal.copy') }}
          </button>
          <button
            type="button"
            class="inline-flex h-9 w-full min-w-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:w-auto"
            @click="downloadConfig"
          >
            <Download class="h-3.5 w-3.5 shrink-0" />
            <span class="truncate">{{ t('siteAdmin.vpnConfigModal.downloadFile', { filename: config.filename }) }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
