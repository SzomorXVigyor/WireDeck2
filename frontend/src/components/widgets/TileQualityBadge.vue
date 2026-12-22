<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { TelemetryQuality } from '../../types/webview'

const { t, te } = useI18n()

defineProps<{
  quality: TelemetryQuality
  error?: string
}>()
</script>

<template>
  <span
    v-if="quality !== 'GOOD'"
    class="shrink-0 rounded px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide"
    :class="quality === 'BAD' ? 'bg-rose-500/20 text-rose-300' : 'bg-amber-500/20 text-amber-300'"
    :title="error || t('operator.widgets.waitingTelemetry')"
  >
    {{ te(`operator.widgets.quality.${quality}`) ? t(`operator.widgets.quality.${quality}`) : quality }}
  </span>
</template>
