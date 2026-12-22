<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Lock, Pencil } from 'lucide-vue-next'
import type { RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  resolveTileEditButtonClass,
  resolveTileEditIconClass,
  resolveTileSize,
} from '../../utils/tiles'
import NumberInputModal from './NumberInputModal.vue'
import WidgetDisplay from './WidgetDisplay.vue'

const { t } = useI18n()

const props = defineProps<{
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
  preview?: boolean
}>()

const emit = defineEmits<{
  write: [mappingId: string, value: number]
}>()

const modalOpen = ref(false)
const tileSize = computed(() => resolveTileSize(props.widget))
const writable = computed(
  () => !props.preview && Boolean(props.mapping) && props.mapping?.protocolAttributes?.accessMode === 'READ_WRITE',
)
const editBtnClass = computed(() => resolveTileEditButtonClass(tileSize.value))
const editIconClass = computed(() => resolveTileEditIconClass(tileSize.value))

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
  <WidgetDisplay
    :widget="widget"
    :mapping="mapping"
    :sample="sample"
    :preview="preview"
    :interactive="writable"
    :untitled-label="t('operator.widgets.numberInput.untitled')"
    :preview-sample-value="50"
    @activate="openModal"
  >
    <template #header-actions>
      <Lock v-if="!preview && !writable" class="h-3.5 w-3.5 text-slate-500" :title="t('operator.widgets.readOnly')" />
    </template>

    <button
      v-if="writable || preview"
      type="button"
      :title="t('operator.widgets.numberInput.setValueTitle')"
      :aria-label="t('operator.widgets.numberInput.setValueTitle')"
      class="absolute z-10 flex items-center justify-center border border-slate-700/70 bg-slate-800/75 text-slate-300 backdrop-blur-xs transition hover:border-sky-500/50 hover:bg-sky-500/15 hover:text-sky-300 group-hover:border-sky-500/40 group-hover:text-sky-300"
      :class="[editBtnClass, preview ? 'pointer-events-none' : '']"
      @click.stop="openModal"
    >
      <Pencil :class="editIconClass" />
    </button>

    <NumberInputModal
      v-if="!preview"
      :open="modalOpen"
      :widget="widget"
      :mapping="mapping"
      :sample="sample"
      @close="modalOpen = false"
      @submit="handleSubmit"
    />
  </WidgetDisplay>
</template>
