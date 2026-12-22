<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Lock } from 'lucide-vue-next'
import type { ColorOption, RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  getTileAccentVisual,
  resolveStateColorValue,
  resolveStateVisual,
  resolveTileAccent,
  resolveTilePaddingClass,
  resolveTileSize,
  resolveTileTitleClass,
} from '../../utils/tiles'

const { t } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
  previewTriggered?: boolean
}>()

const emit = defineEmits<{
  write: [mappingId: string, value: number, pulseMs?: number]
}>()

const pulsing = ref(false)
let pulseTimer: number | null = null

const tileSize = computed(() => resolveTileSize(props.widget))
const accent = computed(() => resolveTileAccent(props.widget))
const accentVisual = computed(() => getTileAccentVisual(accent.value))
const paddingClass = computed(() => resolveTilePaddingClass(tileSize.value))
const titleClass = computed(() => resolveTileTitleClass(tileSize.value))

const label = computed(() => String(props.widget.extra?.label || props.widget.name || t('operator.widgets.button.defaultLabel')))
const triggeredLabel = computed(() => {
  const custom = typeof props.widget.extra?.triggeredLabel === 'string' ? props.widget.extra.triggeredLabel.trim() : ''
  return custom || t('operator.widgets.button.triggered')
})
const triggerTimeMs = computed(() => {
  const v = Number(props.widget.extra?.triggerTimeMs)
  return Number.isFinite(v) && v > 0 ? Math.min(60000, Math.round(v)) : 1000
})
const color = computed<ColorOption>(() => resolveStateColorValue(props.widget.style?.color, 'tile_accent'))
const buttonVisual = computed(() => resolveStateVisual(color.value, accent.value, 'tile_accent'))

const isTriggered = computed(() => (props.preview ? Boolean(props.previewTriggered) : pulsing.value))
const writable = computed(
  () => !props.preview && Boolean(props.mapping) && props.mapping?.protocolAttributes?.accessMode === 'READ_WRITE',
)

const buttonTextClass = computed(() => {
  switch (tileSize.value) {
    case 'xl':
      return 'px-5 py-4 text-2xl sm:text-3xl'
    case 'lg':
      return 'px-4 py-4 text-xl sm:text-2xl'
    case 'wide':
      return 'px-3.5 py-2.5 text-base sm:text-lg'
    case 'tall':
      return 'px-3 py-3 text-base sm:text-lg'
    default:
      return 'px-2.5 py-2 text-sm sm:text-base'
  }
})

function trigger() {
  if (!writable.value || !props.mapping || pulsing.value) return
  pulsing.value = true
  emit('write', props.mapping.id, 1, triggerTimeMs.value)
  pulseTimer = window.setTimeout(() => {
    pulsing.value = false
    pulseTimer = null
  }, triggerTimeMs.value)
}

onUnmounted(() => {
  if (pulseTimer !== null) window.clearTimeout(pulseTimer)
})
</script>

<template>
  <div
    class="wd-tile-surface flex h-full w-full flex-col border transition-colors"
    :class="[accentVisual.surfaceClass, paddingClass]"
    :style="accentVisual.surfaceStyle"
  >
    <div
      class="pointer-events-none absolute inset-x-0 top-0 h-[3px]"
      :class="accent === 'default' ? buttonVisual.barClass : accentVisual.barClass"
      :style="accent === 'default' ? buttonVisual.barStyle : accentVisual.barStyle"
    />

    <!-- Header -->
    <div class="flex shrink-0 items-start justify-between gap-2 pt-0.5">
      <p class="font-semibold leading-snug tracking-tight text-slate-200" :class="titleClass">
        {{ widget.name || t('operator.widgets.button.untitled') }}
      </p>
      <div class="flex shrink-0 items-center gap-1">
        <Lock v-if="!preview && !writable" class="h-3.5 w-3.5 text-slate-500" :title="t('operator.widgets.readOnly')" />
        <span class="rounded bg-slate-800/90 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
          {{ triggerTimeMs }}ms
        </span>
      </div>
    </div>

    <!-- Action Button -->
    <div class="flex min-h-0 flex-1 pt-2.5">
      <button
        type="button"
        :disabled="(!preview && !writable) || pulsing"
        class="inline-flex h-full w-full items-center justify-center rounded-lg font-semibold transition hover:brightness-110 active:scale-[0.985] disabled:opacity-55"
        :class="[
          buttonTextClass,
          preview ? 'pointer-events-none' : '',
          isTriggered ? 'ring-2 ring-white/40 brightness-95' : '',
        ]"
        :style="buttonVisual.buttonStyle"
        @click="trigger"
      >
        <span class="line-clamp-2 break-words text-center">{{ isTriggered ? triggeredLabel : label }}</span>
      </button>
    </div>
  </div>
</template>
