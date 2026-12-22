<script setup lang="ts">
import { computed, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { FontSizeOption, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  extractMultiStates,
  findMatchingMultiState,
  getTileAccentVisual,
  resolveMultiStateTextClass,
  resolveStateVisual,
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
  previewStateIndex?: number
  interactive?: boolean
  untitledLabel?: string
}>()

const emit = defineEmits<{
  activate: []
}>()

const tileSize = computed(() => resolveTileSize(props.widget))
const tileAccent = computed(() => resolveTileAccent(props.widget))
const accentVisual = computed(() => getTileAccentVisual(tileAccent.value))
const states = computed(() => extractMultiStates(props.widget))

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

const effectiveVisual = computed(() =>
  matchedState.value
    ? resolveStateVisual(matchedState.value.color, tileAccent.value, 'tile_accent')
    : accentVisual.value,
)

const { quality, surfaceClass, surfaceStyle, topBarClass, topBarStyle } = useTileSurface(
  toRef(props, 'sample'),
  toRef(props, 'preview'),
  effectiveVisual,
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
    <div class="pointer-events-none absolute inset-x-0 top-0 h-[3px] transition-colors" :class="topBarClass" :style="topBarStyle" />

    <!-- Header -->
    <div class="flex shrink-0 items-start justify-between gap-2 pt-0.5">
      <p class="font-semibold leading-snug tracking-tight text-slate-200" :class="titleClass">
        {{ widget.name || untitledLabel || t('operator.widgets.multiStateDisplay.untitled') }}
      </p>
      <div class="flex shrink-0 items-center gap-1">
        <slot name="header-actions" />
        <TileQualityBadge :quality="quality" :error="sample?.error" />
      </div>
    </div>

    <!-- State Readout -->
    <div class="flex min-w-0 flex-1 items-center justify-center pt-1 text-center">
      <span
        :class="[
          textClass,
          matchedState ? 'text-white' : 'text-slate-400',
          tileSize === 'sm' || tileSize === 'wide' ? 'line-clamp-2' : 'line-clamp-3',
        ]"
        class="min-w-0 break-words font-bold leading-tight tracking-tight"
      >
        {{ displayText }}
      </span>
    </div>

    <slot />
  </div>
</template>
