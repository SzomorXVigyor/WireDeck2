<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Lock } from 'lucide-vue-next'
import type { ColorOption, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  resolveStateColorValue,
  resolveStateVisual,
  resolveTileAccent,
  resolveTilePaddingClass,
  resolveTileSize,
  resolveTileTitleClass,
} from '../../utils/tiles'

const { t, te } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
  previewState?: boolean
}>()

const emit = defineEmits<{
  write: [mappingId: string, value: number]
}>()

const busy = ref(false)
const tileSize = computed(() => resolveTileSize(props.widget))
const tileAccent = computed(() => resolveTileAccent(props.widget))
const paddingClass = computed(() => resolveTilePaddingClass(tileSize.value))
const titleClass = computed(() => resolveTileTitleClass(tileSize.value))

const quality = computed(() => {
  if (props.sample) return props.sample.quality
  return props.preview ? 'GOOD' : 'STALE'
})

const isOn = computed(() => {
  if (props.sample) return (props.sample.value ?? 0) !== 0
  if (props.preview) return props.previewState ?? true
  return false
})

const writable = computed(
  () => !props.preview && Boolean(props.mapping) && props.mapping?.protocolAttributes?.accessMode === 'READ_WRITE',
)
const onLabel = computed(() => String(props.widget.extra?.onLabel || t('operator.widgets.switch.on')))
const offLabel = computed(() => String(props.widget.extra?.offLabel || t('operator.widgets.switch.off')))

const onColor = computed<ColorOption>(() => resolveStateColorValue(props.widget.style?.color, 'tile_accent'))
const offColor = computed<ColorOption>(() => resolveStateColorValue(props.widget.style?.offColor, 'tile_accent'))

const activeStateVisual = computed(() =>
  resolveStateVisual(isOn.value ? onColor.value : offColor.value, tileAccent.value, 'tile_accent'),
)

// Both ON and OFF switch state colors override the base tile accent entirely when quality is GOOD.
const surfaceClass = computed(() => {
  if (quality.value === 'BAD') return 'border-rose-500/45 bg-rose-950/25'
  if (quality.value === 'STALE') return 'border-amber-500/35 bg-slate-900/75'
  return activeStateVisual.value.surfaceClass
})

const surfaceStyle = computed(() => (quality.value === 'GOOD' ? activeStateVisual.value.surfaceStyle : undefined))

const topBarClass = computed(() => {
  if (quality.value === 'BAD') return 'bg-rose-500'
  if (quality.value === 'STALE') return 'bg-amber-400/80'
  return activeStateVisual.value.barClass
})

const topBarStyle = computed(() => (quality.value === 'GOOD' ? activeStateVisual.value.barStyle : undefined))

const trackClass = computed(() => {
  if (isOn.value) return ''
  return activeStateVisual.value.isNeutral ? 'border-slate-700 bg-slate-800' : ''
})

const trackStyle = computed(() =>
  isOn.value ? activeStateVisual.value.switchOnTrackStyle : activeStateVisual.value.switchOffTrackStyle,
)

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

const switchTrackSizeClass = computed(() => {
  if (tileSize.value === 'lg' || tileSize.value === 'xl') return 'h-10 w-18'
  if (tileSize.value === 'wide') return 'h-8 w-15'
  return 'h-7 w-13'
})

const switchThumbClass = computed(() => {
  if (tileSize.value === 'lg' || tileSize.value === 'xl') {
    return isOn.value ? 'h-8 w-8 translate-x-8.5' : 'h-8 w-8 translate-x-1'
  }
  if (tileSize.value === 'wide') {
    return isOn.value ? 'h-6 w-6 translate-x-7.5' : 'h-6 w-6 translate-x-1'
  }
  return isOn.value ? 'h-5 w-5 translate-x-6.5' : 'h-5 w-5 translate-x-1'
})

function toggle() {
  if (!writable.value || !props.mapping || busy.value) return
  busy.value = true
  emit('write', props.mapping.id, isOn.value ? 0 : 1)
  window.setTimeout(() => {
    busy.value = false
  }, 350)
}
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
        {{ widget.name || t('operator.widgets.switch.untitled') }}
      </p>
      <div class="flex shrink-0 items-center gap-1">
        <Lock
          v-if="!preview && !writable"
          class="h-3.5 w-3.5 text-slate-500"
          :title="t('operator.widgets.readOnly')"
        />
        <span
          v-if="quality !== 'GOOD'"
          class="rounded px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide"
          :class="quality === 'BAD' ? 'bg-rose-500/20 text-rose-300' : 'bg-amber-500/20 text-amber-300'"
          :title="sample?.error || t('operator.widgets.waitingTelemetry')"
        >
          {{ te(`operator.widgets.quality.${quality}`) ? t(`operator.widgets.quality.${quality}`) : quality }}
        </span>
      </div>
    </div>

    <!-- Switch Control -->
    <div class="flex min-w-0 flex-1 items-center justify-between gap-2.5 pt-2">
      <span
        class="min-w-0 break-words font-bold leading-tight tracking-tight transition-colors"
        :class="[
          isOn ? 'text-white' : 'text-slate-300',
          labelSizeClass,
          tileSize === 'sm' || tileSize === 'wide' ? 'line-clamp-2' : 'line-clamp-3',
        ]"
      >
        {{ isOn ? onLabel : offLabel }}
      </span>

      <button
        type="button"
        role="switch"
        :aria-checked="isOn"
        :aria-label="`${widget.name || t('operator.widgets.switch.ariaFallback')} (${isOn ? onLabel : offLabel})`"
        :disabled="(!preview && !writable) || busy"
        class="relative inline-flex shrink-0 items-center rounded-full border transition-colors disabled:opacity-45"
        :class="[
          trackClass,
          switchTrackSizeClass,
          preview ? 'pointer-events-none' : '',
        ]"
        :style="trackStyle"
        @click="toggle"
      >
        <span
          class="inline-block transform rounded-full bg-white shadow transition-transform"
          :class="switchThumbClass"
        />
      </button>
    </div>
  </div>
</template>
