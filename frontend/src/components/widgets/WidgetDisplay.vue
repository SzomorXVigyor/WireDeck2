<script setup lang="ts">
import { computed, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { FontSizeOption, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import { clampPrecision, formatPrecisionValue } from '../../utils/precision'
import {
  getTileAccentVisual,
  resolveNumericAffixClass,
  resolveNumericValueClass,
  resolveTileAccent,
  resolveTilePaddingClass,
  resolveTileSize,
  resolveTileTitleClass,
} from '../../utils/tiles'
import TileQualityBadge from './TileQualityBadge.vue'
import { useTileSurface } from './useTileSurface'

const { t } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
  interactive?: boolean
  untitledLabel?: string
  previewSampleValue?: number
}>()

const emit = defineEmits<{
  activate: []
}>()

const tileSize = computed(() => resolveTileSize(props.widget))
const accentVisual = computed(() => getTileAccentVisual(resolveTileAccent(props.widget)))

const { quality, surfaceClass, surfaceStyle, topBarClass, topBarStyle } = useTileSurface(
  toRef(props, 'sample'),
  toRef(props, 'preview'),
  accentVisual,
)

const precision = computed(() => {
  const raw = props.widget.extra?.precision
  if (raw !== undefined && raw !== null && raw !== '') return clampPrecision(raw)
  return clampPrecision(props.mapping?.protocolAttributes?.precision ?? 0)
})

const prefix = computed(() => String(props.widget.extra?.prefix || ''))
const unit = computed(() => {
  const raw = props.widget.extra?.unit
  if (raw !== undefined && raw !== null && String(raw).trim() !== '') return String(raw)
  return String(props.mapping?.protocolAttributes?.unit || '')
})

const displayValue = computed(() => {
  if (props.sample) {
    return formatPrecisionValue(props.sample.value, precision.value)
  }
  if (props.preview) {
    const p = precision.value
    const base = props.previewSampleValue ?? (p > 0 ? 24.5 : 42)
    const sampleRaw = p > 0 ? Math.round(base * Math.pow(10, p)) : base
    return formatPrecisionValue(sampleRaw, p)
  }
  return formatPrecisionValue(undefined, precision.value)
})

const fontSize = computed<FontSizeOption>(() => (props.widget.style?.fontSize as FontSizeOption) || 'lg')
const valueClass = computed(() => resolveNumericValueClass(fontSize.value, tileSize.value))
const affixClass = computed(() => resolveNumericAffixClass(fontSize.value, tileSize.value))
const paddingClass = computed(() => resolveTilePaddingClass(tileSize.value))
const titleClass = computed(() => resolveTileTitleClass(tileSize.value))
</script>

<template>
  <div
    class="wd-tile-surface group flex h-full w-full flex-col border transition-colors"
    :class="[
      surfaceClass,
      paddingClass,
      interactive ? 'cursor-pointer hover:border-sky-500/60' : '',
    ]"
    :style="surfaceStyle"
    @click="interactive && emit('activate')"
  >
    <div class="pointer-events-none absolute inset-x-0 top-0 h-[3px]" :class="topBarClass" :style="topBarStyle" />

    <!-- Header -->
    <div class="flex shrink-0 items-start justify-between gap-2 pt-0.5">
      <p class="font-semibold leading-snug tracking-tight text-slate-200" :class="titleClass">
        {{ widget.name || untitledLabel || t('operator.widgets.display.untitled') }}
      </p>
      <div class="flex shrink-0 items-center gap-1">
        <slot name="header-actions" />
        <TileQualityBadge :quality="quality" :error="sample?.error" />
      </div>
    </div>

    <!-- Metric Readout -->
    <div class="flex min-w-0 flex-1 items-center justify-center pt-1 text-center">
      <div class="flex min-w-0 flex-wrap items-baseline justify-center gap-x-1.5 gap-y-0.5">
        <span v-if="prefix" :class="affixClass" class="shrink-0 font-semibold leading-none text-slate-400">
          {{ prefix }}
        </span>
        <span
          :class="valueClass"
          class="min-w-0 break-all font-mono font-bold tabular-nums leading-none tracking-tight text-white"
        >
          {{ displayValue }}
        </span>
        <span v-if="unit" :class="affixClass" class="shrink-0 font-semibold leading-none text-slate-300">
          {{ unit }}
        </span>
      </div>
    </div>

    <slot />
  </div>
</template>
