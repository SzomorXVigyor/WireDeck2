<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Lock, Pencil } from 'lucide-vue-next'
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
import MultiStateSelectModal from './MultiStateSelectModal.vue'

const { t, te } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
  previewStateIndex?: number
}>()

const emit = defineEmits<{
  write: [mappingId: string, value: number]
}>()

const modalOpen = ref(false)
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

const writable = computed(
  () => !props.preview && Boolean(props.mapping) && props.mapping?.protocolAttributes?.accessMode === 'READ_WRITE',
)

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

function openModal() {
  if (!writable.value) return
  modalOpen.value = true
}

function handleSubmit(rawValue: number) {
  if (!props.mapping) return
  emit('write', props.mapping.id, rawValue)
}
</script>

<template>
  <div
    class="wd-tile-surface group flex h-full w-full flex-col justify-between border transition-colors"
    :class="[
      surfaceClass,
      tileSize === 'sm' ? 'p-3' : 'p-3.5 sm:p-4',
      writable ? 'cursor-pointer hover:border-sky-500/60' : '',
    ]"
    :style="surfaceStyle"
    @click="openModal"
  >
    <div class="pointer-events-none absolute inset-x-0 top-0 h-[3px] transition-colors" :class="topBarClass" :style="topBarStyle" />

    <!-- Header -->
    <div class="flex items-start justify-between gap-2 pt-0.5">
      <p
        class="font-semibold leading-snug tracking-tight text-slate-200"
        :class="tileSize === 'sm' ? 'line-clamp-2 text-[11px] sm:text-xs' : 'truncate text-xs sm:text-[13px]'"
      >
        {{ widget.name || t('operator.widgets.multiStateSelector.untitled') }}
      </p>
      <div class="flex shrink-0 items-center gap-1">
        <Lock v-if="!preview && !writable" class="h-3.5 w-3.5 text-slate-500" :title="t('operator.widgets.readOnly')" />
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

    <!-- State Readout + Change State Affordance -->
    <div
      class="flex min-w-0 flex-1 items-end justify-between gap-2"
      :class="isHero ? 'items-center py-2' : 'pt-2'"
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

      <button
        v-if="writable || preview"
        type="button"
        :title="t('operator.widgets.multiStateSelector.selectStateTitle')"
        :aria-label="t('operator.widgets.multiStateSelector.selectStateTitle')"
        class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-slate-700/70 bg-slate-800/70 text-slate-300 transition hover:border-sky-500/50 hover:bg-sky-500/15 hover:text-sky-300 group-hover:border-sky-500/40 group-hover:text-sky-300"
        :class="preview ? 'pointer-events-none' : ''"
        @click.stop="openModal"
      >
        <Pencil class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- Subtle Footer on Tall / Large Tiles -->
    <div
      v-if="isHero"
      class="flex items-center justify-between gap-2 border-t border-slate-800/60 pt-2 text-[10px] text-slate-400"
    >
      <span class="truncate font-mono">{{ mapping?.name || t('operator.widgets.multiStateSelector.fallback') }}</span>
      <span class="shrink-0 font-mono text-slate-500">
        {{ t('operator.widgets.multiStateSelector.statesCount', { count: states.length }) }}
      </span>
    </div>

    <MultiStateSelectModal
      v-if="!preview"
      :open="modalOpen"
      :widget="widget"
      :mapping="mapping"
      :sample="sample"
      @close="modalOpen = false"
      @submit="handleSubmit"
    />
  </div>
</template>
