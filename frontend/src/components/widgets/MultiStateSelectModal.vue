<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ListChecks, X } from 'lucide-vue-next'
import type { RegisterMapping, TelemetrySample, WebviewWidget } from '../../types/webview'
import {
  extractMultiStates,
  findMatchingMultiState,
  resolveStateVisual,
  resolveTileAccent,
} from '../../utils/tiles'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'

const { t } = useI18n()

const props = defineProps<{
  open: boolean
  widget: WebviewWidget
  mapping?: RegisterMapping
  sample?: TelemetrySample
}>()

const emit = defineEmits<{
  close: []
  submit: [rawValue: number]
}>()

const selectedKey = ref('')

const tileAccent = computed(() => resolveTileAccent(props.widget))
const states = computed(() => extractMultiStates(props.widget))
const currentState = computed(() => findMatchingMultiState(states.value, props.sample?.value))

const stateOptions = computed<SelectOption<string>[]>(() =>
  states.value.map((st) => ({
    value: String(st.value),
    label: st.text,
    color: resolveStateVisual(st.color, tileAccent.value, 'tile_accent').hex,
  })),
)

const selectedState = computed(
  () => states.value.find((st) => String(st.value) === selectedKey.value) ?? null,
)

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      selectedKey.value = currentState.value ? String(currentState.value.value) : ''
    }
  },
)

function handleSave() {
  if (!selectedState.value) return
  emit('submit', selectedState.value.value)
  emit('close')
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open) {
    emit('close')
  }
}

onMounted(() => document.addEventListener('keydown', onKeydown))
onUnmounted(() => document.removeEventListener('keydown', onKeydown))
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <form
        class="max-h-[90dvh] w-full max-w-sm overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl"
        @submit.prevent="handleSave"
      >
        <div class="flex items-center justify-between border-b border-slate-800 px-5 py-4">
          <div class="flex min-w-0 items-center gap-3">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-sky-500/15 text-sky-400">
              <ListChecks class="h-4 w-4" />
            </div>
            <div class="min-w-0">
              <h3 class="truncate text-sm font-semibold text-white">
                {{ t('operator.widgets.multiStateSelector.selectState') }}
              </h3>
              <p class="truncate text-xs text-slate-400">{{ widget.name }}</p>
            </div>
          </div>
          <button
            type="button"
            :aria-label="t('common.actions.closeModal')"
            class="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="px-5 py-4">
          <CustomSelect
            v-if="stateOptions.length > 0"
            v-model="selectedKey"
            :options="stateOptions"
            :placeholder="t('operator.widgets.multiStateSelector.selectStatePlaceholder')"
            :aria-label="widget.name || t('operator.widgets.multiStateSelector.selectState')"
          />
          <p v-else class="rounded-lg border border-dashed border-slate-800 px-3 py-4 text-center text-xs text-slate-500">
            {{ t('operator.widgets.multiStateSelector.noStatesConfigured') }}
          </p>
        </div>

        <div class="flex justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
          <button
            type="button"
            class="rounded-lg border border-slate-700 bg-slate-800 px-3.5 py-1.5 text-xs font-medium text-slate-200 hover:bg-slate-700"
            @click="emit('close')"
          >
            {{ t('common.actions.cancel') }}
          </button>
          <button
            type="submit"
            :disabled="!selectedState"
            class="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-semibold text-slate-950 hover:bg-sky-400 disabled:cursor-not-allowed disabled:opacity-40"
          >
            {{ t('operator.widgets.multiStateSelector.applyState') }}
          </button>
        </div>
      </form>
    </div>
  </Teleport>
</template>
