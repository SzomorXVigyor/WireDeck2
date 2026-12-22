<script setup lang="ts">
import { computed, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ColorOption, LampMode, LampStateConfig, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  resolveStateColorValue,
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
  previewState?: boolean
}>()

const tileSize = computed(() => resolveTileSize(props.widget))
const tileAccent = computed(() => resolveTileAccent(props.widget))
const paddingClass = computed(() => resolveTilePaddingClass(tileSize.value))
const titleClass = computed(() => resolveTileTitleClass(tileSize.value))

const hasData = computed(() => Boolean(props.sample) || Boolean(props.preview))

const isOn = computed(() => {
  if (props.sample) return (props.sample.value ?? 0) !== 0
  if (props.preview) return props.previewState ?? true
  return false
})

function readStateCfg(key: 'on' | 'off'): LampStateConfig {
  const raw = (props.widget.extra?.[key] as Partial<LampStateConfig> | undefined) || {}
  if (key === 'on') {
    return {
      mode: (raw.mode as LampMode) || 'on',
      color: resolveStateColorValue(raw.color, 'tile_accent'),
      text: raw.text ?? String(props.widget.extra?.onLabel || t('operator.widgets.lamp.on')),
    }
  }
  return {
    mode: (raw.mode as LampMode) || 'off',
    color: resolveStateColorValue(raw.color, 'tile_accent'),
    text: raw.text ?? String(props.widget.extra?.offLabel || t('operator.widgets.lamp.off')),
  }
}

const activeState = computed<LampStateConfig>(() => readStateCfg(isOn.value ? 'on' : 'off'))
// Both ON and OFF lamp state colors override the base tile accent entirely when data is GOOD.
const stateVisual = computed(() => resolveStateVisual(activeState.value.color as ColorOption, tileAccent.value, 'tile_accent'))

const { quality, surfaceClass, surfaceStyle, topBarClass, topBarStyle } = useTileSurface(
  toRef(props, 'sample'),
  toRef(props, 'preview'),
  stateVisual,
)

const isLit = computed(() => quality.value === 'GOOD' && hasData.value && activeState.value.mode !== 'off')

const dotClass = computed(() => {
  if (quality.value === 'BAD') return 'bg-rose-500/30 border-rose-500'
  if (quality.value === 'STALE' || !hasData.value) return 'bg-amber-500/20 border-amber-500/60'
  if (activeState.value.mode === 'blink') return 'wd-tile-blink animate-pulse'
  return ''
})

const dotStyle = computed(() => {
  if (quality.value !== 'GOOD' || !hasData.value) return undefined
  return activeState.value.mode === 'off' ? stateVisual.value.lampDimDotStyle : stateVisual.value.lampLitDotStyle
})

const beaconSizeClass = computed(() => {
  switch (tileSize.value) {
    case 'xl':
      return 'h-16 w-16'
    case 'lg':
      return 'h-14 w-14'
    case 'wide':
      return 'h-10 w-10'
    case 'tall':
      return 'h-9 w-9'
    default:
      return 'h-7 w-7'
  }
})

const labelSizeClass = computed(() => {
  switch (tileSize.value) {
    case 'xl':
      return 'text-4xl sm:text-5xl'
    case 'lg':
      return 'text-3xl sm:text-4xl'
    case 'wide':
      return 'text-xl sm:text-2xl'
    case 'tall':
      return 'text-lg sm:text-xl'
    default:
      return 'text-base sm:text-lg'
  }
})
</script>

<template>
  <div
    class="wd-tile-surface flex h-full w-full flex-col border transition-colors"
    :class="[surfaceClass, paddingClass]"
    :style="surfaceStyle"
  >
    <div class="pointer-events-none absolute inset-x-0 top-0 h-[3px] transition-colors" :class="topBarClass" :style="topBarStyle" />

    <!-- Header -->
    <div class="flex shrink-0 items-start justify-between gap-2 pt-0.5">
      <p class="font-semibold leading-snug tracking-tight text-slate-200" :class="titleClass">
        {{ widget.name || t('operator.widgets.lamp.untitled') }}
      </p>
      <TileQualityBadge :quality="quality" :error="sample?.error" />
    </div>

    <!-- Lamp Beacon + Status Text -->
    <div class="flex min-w-0 flex-1 items-center gap-3 pt-2">
      <div
        class="shrink-0 rounded-full border-2 transition-all duration-200"
        :class="[dotClass, beaconSizeClass]"
        :style="dotStyle"
      />
      <span
        class="min-w-0 break-words font-bold leading-tight tracking-tight"
        :class="[
          isLit ? 'text-white' : 'text-slate-300',
          labelSizeClass,
          tileSize === 'sm' || tileSize === 'wide' ? 'line-clamp-2' : 'line-clamp-3',
        ]"
      >
        {{ hasData ? activeState.text : t('operator.widgets.lamp.noData') }}
      </span>
    </div>
  </div>
</template>
