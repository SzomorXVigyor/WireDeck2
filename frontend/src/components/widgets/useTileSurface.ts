import { computed, type CSSProperties, type Ref } from 'vue'
import type { TelemetryQuality, TelemetrySample } from '../../types/webview'

export interface TileVisualLike {
  surfaceClass: string
  surfaceStyle?: CSSProperties
  barClass: string
  barStyle?: CSSProperties
}

export function useTileSurface(
  sample: Ref<TelemetrySample | undefined>,
  preview: Ref<boolean | undefined>,
  visual: Ref<TileVisualLike>,
) {
  const quality = computed<TelemetryQuality>(() => {
    if (sample.value) return sample.value.quality
    return preview.value ? 'GOOD' : 'STALE'
  })

  const surfaceClass = computed(() => {
    if (quality.value === 'BAD') return 'border-rose-500/45 bg-rose-950/25'
    if (quality.value === 'STALE') return 'border-amber-500/35 bg-slate-900/75'
    return visual.value.surfaceClass
  })

  const surfaceStyle = computed(() => (quality.value === 'GOOD' ? visual.value.surfaceStyle : undefined))

  const topBarClass = computed(() => {
    if (quality.value === 'BAD') return 'bg-rose-500'
    if (quality.value === 'STALE') return 'bg-amber-400/80'
    return visual.value.barClass
  })

  const topBarStyle = computed(() => (quality.value === 'GOOD' ? visual.value.barStyle : undefined))

  return { quality, surfaceClass, surfaceStyle, topBarClass, topBarStyle }
}
