<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { FontSizeOption, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  extractMultiStates,
  findMatchingMultiState,
  getTileAccentVisual,
  resolveMultiStateTextClass,
  resolveStateVisual,
  resolveTileAccent,
  resolveTileSize,
} from '../../utils/tiles'

const { t, te } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
  previewStateIndex?: number
}>()

const tileSize = computed(() => resolveTileSize(props.widget))
const tileAccent = computed(() => resolveTileAccent(props.widget))
const accentVisual = computed(() => getTileAccentVisual(tileAccent.value))
const states = computed(() => extractMultiStates(props.widget))

const quality = computed(() => {
  if (props.sample) return props.sample.quality
  return props.preview ? 'GOOD' : 'STALE'
})

const matchedState = computed(() => {
  if (props.sample) {
    return findMatchingMultiState(states.value, props.sample.value)
  }
  if (props.preview && states.value.length > 0) {
    const idx = Math.max(0, Math.min(states.value.length - 1, props.previewStateIndex ?? 0))
    return states.value[idx] ?? null
  }
  return null
})

const stateVisual = computed(() =>
  matchedState.value ? resolveStateVisual(matchedState.value.color, tileAccent.value, 'tile_accent') : null,
)

const hasNumericSample = computed(
  () => props.sample !== undefined && props.sample.value !== null && Number.isFinite(props.sample.value),
)

const displayText = computed(() => {
  if (matchedState.value) return matchedState.value.text
  if (hasNumericSample.value) {
    return t('operator.widgets.multiState.unknown')
  }
  return '--'
})

const fontSize = computed<FontSizeOption>(() => (props.widget.style?.fontSize as FontSizeOption) || 'lg')
const textClass = computed(() => resolveMultiStateTextClass(fontSize.value, tileSize.value))

const surfaceClass = computed(() => {
  if (quality.value === 'BAD') return 'border-rose-500/45 bg-rose-950/25'
  if (quality.value === 'STALE') return 'border-amber-500/35 bg-slate-900/75'
  return stateVisual.value ? stateVisual.value.surfaceClass : accentVisual.value.surfaceClass
})

const surfaceStyle = computed(() => {
  if (quality.value !== 'GOOD') return undefined
  return stateVisual.value ? stateVisual.value.surfaceStyle : accentVisual.value.surfaceStyle
})

const topBarClass = computed(() => {
  if (quality.value === 'BAD') return 'bg-rose-500'
  if (quality.value === 'STALE') return 'bg-amber-400/80'
  return stateVisual.value ? stateVisual.value.barClass : accentVisual.value.barClass
})

const topBarStyle = computed(() => {
  if (quality.value !== 'GOOD') return undefined
  return stateVisual.value ? stateVisual.value.barStyle : accentVisual.value.barStyle
})

const isHero = computed(() => tileSize.value === 'lg' || tileSize.value === 'tall')
</script>

<template>
  <div
    class="wd-tile-surface flex h-full w-full flex-col justify-between border transition-colors"
    :class="[surfaceClass, tileSize === 'sm' ? 'p-3' : 'p-3.5 sm:p-4']"
    :style="surfaceStyle"
  >
    <div class="pointer-events-none absolute inset-x-0 top-0 h-[3px] transition-colors" :class="topBarClass" :style="topBarStyle" />

    <!-- Header -->
    <div class="flex items-start justify-between gap-2 pt-0.5">
      <p
        class="font-semibold leading-snug tracking-tight text-slate-200"
        :class="tileSize === 'sm' ? 'line-clamp-2 text-[11px] sm:text-xs' : 'truncate text-xs sm:text-[13px]'"
      >
        {{ widget.name || t('operator.widgets.multiStateDisplay.untitled') }}
      </p>
      <span
        v-if="quality !== 'GOOD'"
        class="shrink-0 rounded px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide"
        :class="quality === 'BAD' ? 'bg-rose-500/20 text-rose-300' : 'bg-amber-500/20 text-amber-300'"
        :title="sample?.error || t('operator.widgets.waitingTelemetry')"
      >
        {{ te(`operator.widgets.quality.${quality}`) ? t(`operator.widgets.quality.${quality}`) : quality }}
      </span>
    </div>

    <!-- State Readout -->
    <div
      class="flex min-w-0 flex-1 flex-col"
      :class="isHero ? 'justify-center py-2' : 'justify-end pt-2'"
    >
      <div class="flex min-w-0 items-center gap-2">
        <span
          v-if="stateVisual && quality === 'GOOD'"
          class="shrink-0 rounded-full border border-white/25"
          :class="tileSize === 'sm' ? 'h-2.5 w-2.5' : isHero ? 'h-3.5 w-3.5' : 'h-3 w-3'"
          :style="{ backgroundColor: stateVisual.hex }"
        />
        <span
          :class="[textClass, matchedState ? 'text-white' : 'text-slate-400']"
          class="min-w-0 line-clamp-2 break-words font-bold leading-tight tracking-tight"
        >
          {{ displayText }}
        </span>
      </div>
    </div>

    <!-- Subtle Footer on Tall / Large Tiles -->
    <div
      v-if="isHero"
      class="flex items-center justify-between gap-2 border-t border-slate-800/60 pt-2 text-[10px] text-slate-400"
    >
      <span class="truncate font-mono">{{ mapping?.name || t('operator.widgets.multiStateDisplay.fallback') }}</span>
    </div>
  </div>
</template>
