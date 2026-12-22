<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronUp, Pencil, Plus, Trash2, X } from 'lucide-vue-next'
import type { ColorOption, RegisterMapping, TileAccent } from '../../types/webview'
import { isSignedDataType, rawTypeBounds } from '../../utils/precision'
import {
  MAX_MULTISTATE_STATES,
  MULTISTATE_DEFAULT_COLORS,
  resolveStateVisual,
} from '../../utils/tiles'
import { firstError, validateRequiredText } from '../../utils/validation'
import { useToastStore } from '../../stores/toast'
import NumericTextInput from '../NumericTextInput.vue'
import ColorMatrixPicker from './ColorMatrixPicker.vue'

export interface MultiStateDraft {
  uid: number
  value: string
  text: string
  color: ColorOption
}

const props = defineProps<{
  modelValue: MultiStateDraft[]
  tileAccent: TileAccent
  boundMapping?: RegisterMapping
  error?: string | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: MultiStateDraft[]]
}>()

const { t } = useI18n()
const toast = useToastStore()

let localSeq = 1000
const modalOpen = ref(false)
const editingUid = ref<number | null>(null)
const draftValue = ref('')
const draftText = ref('')
const draftColor = ref<ColorOption>(MULTISTATE_DEFAULT_COLORS[0])
const draftSubmitted = ref(false)
const draftTouched = ref<Record<string, boolean>>({})

const dataType = computed(() => props.boundMapping?.protocolAttributes?.dataType)
const allowDecimal = computed(() => !dataType.value || dataType.value === 'FLOAT32')
const allowNegative = computed(() => !dataType.value || isSignedDataType(dataType.value))
const typeBounds = computed(() => (dataType.value ? rawTypeBounds(dataType.value) : null))

const draftErrors = computed(() => {
  let valueErr: string | null = null
  const raw = draftValue.value.trim()
  if (!raw || raw === '-' || raw === '.' || raw === '-.') {
    valueErr = t('siteAdmin.widgetEditor.multiState.modal.valueRequired')
  } else {
    const num = Number(raw)
    if (!Number.isFinite(num)) {
      valueErr = t('common.validation.invalidNumber')
    } else if (!allowNegative.value && num < 0) {
      valueErr = t('common.validation.unsignedNegative')
    } else if (!allowDecimal.value && !Number.isInteger(num)) {
      valueErr = t('common.validation.valueWholeNumber')
    } else if (typeBounds.value && (num < typeBounds.value.min || num > typeBounds.value.max)) {
      valueErr = t('siteAdmin.widgetEditor.multiState.modal.valueOutOfRange', {
        min: typeBounds.value.min,
        max: typeBounds.value.max,
      })
    } else {
      const normalized = num === 0 ? 0 : num
      const dup = props.modelValue.some((row) => {
        if (row.uid === editingUid.value) return false
        const other = Number(row.value)
        return Number.isFinite(other) && Math.abs((other === 0 ? 0 : other) - normalized) < 1e-6
      })
      if (dup) {
        valueErr = t('siteAdmin.widgetEditor.multiState.modal.duplicateValue')
      }
    }
  }

  return {
    value: valueErr,
    text: validateRequiredText(draftText.value, t('siteAdmin.widgetEditor.multiState.modal.stateTextField'), {
      min: 1,
      max: 64,
    }),
  }
})

function showDraftErr(field: 'value' | 'text'): string | null {
  return draftSubmitted.value || draftTouched.value[field] ? draftErrors.value[field] : null
}

function nextSuggestedValue(): string {
  const used = new Set<number>()
  for (const row of props.modelValue) {
    const n = Number(row.value)
    if (Number.isFinite(n)) used.add(n === 0 ? 0 : n)
  }
  const maxVal = typeBounds.value?.max ?? 65535
  for (let candidate = 0; candidate <= Math.min(maxVal, 100); candidate++) {
    if (!used.has(candidate)) return String(candidate)
  }
  return ''
}

function openAddModal() {
  if (props.modelValue.length >= MAX_MULTISTATE_STATES) return
  editingUid.value = null
  draftValue.value = nextSuggestedValue()
  draftText.value = ''
  draftColor.value =
    MULTISTATE_DEFAULT_COLORS[props.modelValue.length % MULTISTATE_DEFAULT_COLORS.length]
  draftSubmitted.value = false
  draftTouched.value = {}
  modalOpen.value = true
}

function openEditModal(row: MultiStateDraft) {
  editingUid.value = row.uid
  draftValue.value = row.value
  draftText.value = row.text
  draftColor.value = row.color
  draftSubmitted.value = false
  draftTouched.value = {}
  modalOpen.value = true
}

function saveModal() {
  draftSubmitted.value = true
  const err = firstError(draftErrors.value)
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const num = Number(draftValue.value.trim())
  const normalizedVal = String(num === 0 ? 0 : num)
  if (editingUid.value !== null) {
    emit(
      'update:modelValue',
      props.modelValue.map((row) =>
        row.uid === editingUid.value
          ? {
              ...row,
              value: normalizedVal,
              text: draftText.value.trim(),
              color: draftColor.value,
            }
          : row,
      ),
    )
  } else {
    emit('update:modelValue', [
      ...props.modelValue,
      {
        uid: Date.now() + localSeq++,
        value: normalizedVal,
        text: draftText.value.trim(),
        color: draftColor.value,
      },
    ])
  }
  modalOpen.value = false
}

function removeRow(uid: number) {
  if (props.modelValue.length <= 1) return
  emit(
    'update:modelValue',
    props.modelValue.filter((row) => row.uid !== uid),
  )
}

function moveRow(index: number, delta: -1 | 1) {
  const target = index + delta
  if (target < 0 || target >= props.modelValue.length) return
  const next = [...props.modelValue]
  const [moved] = next.splice(index, 1)
  if (!moved) return
  next.splice(target, 0, moved)
  emit('update:modelValue', next)
}

function onGlobalKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && modalOpen.value) {
    e.stopPropagation()
    modalOpen.value = false
  }
}

onMounted(() => document.addEventListener('keydown', onGlobalKeydown, true))
onUnmounted(() => document.removeEventListener('keydown', onGlobalKeydown, true))
</script>

<template>
  <div class="space-y-3 rounded-xl border border-slate-800 bg-slate-950/60 p-4">
    <div class="flex items-center justify-between gap-2">
      <p class="text-[11px] font-semibold uppercase tracking-wider text-emerald-300">
        {{ t('siteAdmin.widgetEditor.multiState.statesCount', { count: modelValue.length, max: MAX_MULTISTATE_STATES }) }}
      </p>
      <button
        v-if="modelValue.length < MAX_MULTISTATE_STATES"
        type="button"
        class="inline-flex h-8 items-center gap-1 rounded-lg border border-amber-500/45 bg-amber-500/15 px-2.5 text-[11px] font-semibold text-amber-200 transition hover:bg-amber-500/25"
        @click="openAddModal"
      >
        <Plus class="h-3.5 w-3.5" />
        {{ t('siteAdmin.widgetEditor.multiState.addState') }}
      </button>
    </div>

    <p v-if="error" class="text-[11px] text-rose-400">
      {{ error }}
    </p>

    <div
      v-if="modelValue.length > 0"
      class="divide-y divide-slate-800/80 overflow-hidden rounded-lg border border-slate-800 bg-slate-900/70"
    >
      <div
        v-for="(row, idx) in modelValue"
        :key="row.uid"
        class="flex items-center justify-between gap-2.5 px-3 py-2.5"
      >
        <div class="flex min-w-0 items-center gap-2.5">
          <span
            class="h-3.5 w-3.5 shrink-0 rounded-full border border-white/25"
            :style="{ backgroundColor: resolveStateVisual(row.color, tileAccent).hex }"
          />
          <div class="min-w-0">
            <p class="truncate text-xs font-medium text-white">
              {{ row.text || t('siteAdmin.widgetEditor.multiState.stateNumber', { num: idx + 1 }) }}
            </p>
            <div class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-slate-400">
              <span class="rounded bg-slate-800 px-1.5 py-0.2 font-mono text-slate-300">
                {{ t('siteAdmin.widgetEditor.multiState.valuePrefix', { value: row.value }) }}
              </span>
              <span class="font-mono text-slate-500">
                {{
                  row.color === 'tile_accent'
                    ? t('siteAdmin.colorPicker.defaultLabel')
                    : resolveStateVisual(row.color, tileAccent).hex
                }}
              </span>
            </div>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-1">
          <button
            v-if="modelValue.length > 1"
            type="button"
            :disabled="idx === 0"
            :title="t('siteAdmin.widgetEditor.multiState.moveUp')"
            :aria-label="t('siteAdmin.widgetEditor.multiState.moveUp')"
            class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-slate-700/80 bg-slate-800/80 text-slate-300 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-35"
            @click="moveRow(idx, -1)"
          >
            <ChevronUp class="h-3.5 w-3.5" />
          </button>
          <button
            v-if="modelValue.length > 1"
            type="button"
            :disabled="idx === modelValue.length - 1"
            :title="t('siteAdmin.widgetEditor.multiState.moveDown')"
            :aria-label="t('siteAdmin.widgetEditor.multiState.moveDown')"
            class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-slate-700/80 bg-slate-800/80 text-slate-300 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-35"
            @click="moveRow(idx, 1)"
          >
            <ChevronDown class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            :title="t('siteAdmin.widgetEditor.multiState.editState')"
            :aria-label="t('siteAdmin.widgetEditor.multiState.editState')"
            class="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700"
            @click="openEditModal(row)"
          >
            <Pencil class="h-3 w-3" />
            {{ t('siteAdmin.widgetEditor.graph.editShort') }}
          </button>
          <button
            v-if="modelValue.length > 1"
            type="button"
            :title="t('siteAdmin.widgetEditor.multiState.removeState')"
            :aria-label="t('siteAdmin.widgetEditor.multiState.removeState')"
            class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
            @click="removeRow(row.uid)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </div>

    <p v-else class="rounded-lg border border-dashed border-slate-800 px-3 py-4 text-center text-xs text-slate-500">
      {{ t('siteAdmin.widgetEditor.multiState.emptyStates', { max: MAX_MULTISTATE_STATES }) }}
    </p>

    <!-- SEPARATE MODAL: ADD / EDIT STATE -->
    <Teleport to="body">
      <div
        v-if="modalOpen"
        class="fixed inset-0 z-[60] flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
        @click.self="modalOpen = false"
      >
        <form
          novalidate
          class="max-h-[90dvh] w-full max-w-md space-y-4 overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6"
          @submit.prevent="saveModal"
        >
          <div class="flex items-center justify-between gap-2">
            <h3 class="text-sm font-semibold text-white">
              {{
                editingUid !== null
                  ? t('siteAdmin.widgetEditor.multiState.modal.editTitle')
                  : t('siteAdmin.widgetEditor.multiState.modal.addTitle')
              }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="modalOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.widgetEditor.multiState.modal.matchValueLabel') }}
            </label>
            <NumericTextInput
              v-model="draftValue"
              :allow-decimal="allowDecimal"
              :allow-negative="allowNegative"
              :min="typeBounds?.min"
              :max="typeBounds?.max"
              required
              placeholder="0"
              input-class="bg-slate-950"
              :external-error="showDraftErr('value')"
              @blur="draftTouched['value'] = true"
            />
            <p v-if="typeBounds && dataType" class="mt-1 text-[11px] text-slate-500">
              {{
                t('siteAdmin.widgetEditor.registerTypeLimit', {
                  dataType,
                  min: typeBounds.min,
                  max: typeBounds.max,
                })
              }}
            </p>
          </div>

          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.widgetEditor.multiState.modal.stateTextLabel') }}
            </label>
            <input
              v-model="draftText"
              maxlength="64"
              :placeholder="t('siteAdmin.widgetEditor.multiState.modal.stateTextPlaceholder')"
              class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-xs text-white focus:outline-none"
              :class="showDraftErr('text') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
              @blur="draftTouched.text = true"
            />
            <p v-if="showDraftErr('text')" class="mt-1 text-[11px] text-rose-400">
              {{ showDraftErr('text') }}
            </p>
          </div>

          <div>
            <label class="mb-1.5 block text-xs text-slate-400">
              {{ t('siteAdmin.widgetEditor.multiState.modal.stateColorLabel') }}
            </label>
            <ColorMatrixPicker v-model="draftColor" mode="state" :tile-accent="tileAccent" />
          </div>

          <div class="flex justify-end gap-2 pt-2">
            <button
              type="button"
              class="h-9 rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 hover:bg-slate-800"
              @click="modalOpen = false"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              class="h-9 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 hover:bg-amber-400"
            >
              {{
                editingUid !== null
                  ? t('siteAdmin.widgetEditor.multiState.modal.saveState')
                  : t('siteAdmin.widgetEditor.multiState.addState')
              }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>
  </div>
</template>
