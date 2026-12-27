<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { normalizeNumericText } from '../utils/precision'

// Uses type="text" with inputmode instead of <input type="number"> to prevent accidental wheel increments
// and browser-inconsistent decimal or leading-minus handling.
const props = withDefaults(
  defineProps<{
    id?: string
    modelValue: string | number | null | undefined
    min?: number
    max?: number
    allowDecimal?: boolean
    allowNegative?: boolean
    required?: boolean
    placeholder?: string
    disabled?: boolean
    inputClass?: string
    externalError?: string | null
    hideError?: boolean
  }>(),
  {
    id: undefined,
    allowDecimal: false,
    allowNegative: false,
    required: false,
    placeholder: '',
    disabled: false,
    inputClass: '',
    externalError: null,
    hideError: false,
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  blur: []
}>()

const { t } = useI18n()
const rawText = ref('')
const touched = ref(false)

watch(
  () => props.modelValue,
  (val) => {
    const next = val === null || val === undefined ? '' : String(val)
    if (rawText.value !== next) {
      rawText.value = next
    }
  },
  { immediate: true },
)

const validationError = computed<string | null>(() => {
  const s = rawText.value.trim()
  if (s === '') {
    return props.required ? t('common.validation.valueRequired') : null
  }
  if (s === '-' || s === '.' || s === '-.') {
    return t('common.validation.enterValidNumber')
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    return t('common.validation.invalidNumber')
  }
  if (!props.allowNegative && n < 0) {
    return t('common.validation.mustBeNonNegative')
  }
  if (!props.allowDecimal && !Number.isInteger(n)) {
    return t('common.validation.valueWholeNumber')
  }
  if (props.min !== undefined && n < props.min) {
    return t('common.validation.valueAtLeast', { min: props.min })
  }
  if (props.max !== undefined && n > props.max) {
    return t('common.validation.valueAtMost', { max: props.max })
  }
  return null
})

function onKeyDown(e: KeyboardEvent) {
  if (
    e.ctrlKey ||
    e.metaKey ||
    e.key === 'Backspace' ||
    e.key === 'Delete' ||
    e.key === 'ArrowLeft' ||
    e.key === 'ArrowRight' ||
    e.key === 'Tab' ||
    e.key === 'Home' ||
    e.key === 'End' ||
    e.key === 'Enter'
  ) {
    return
  }
  if (e.key >= '0' && e.key <= '9') return
  if (e.key === '-') {
    const el = e.target as HTMLInputElement
    if (props.allowNegative && el.selectionStart === 0 && !el.value.startsWith('-')) return
    e.preventDefault()
    return
  }
  if (e.key === '.' || e.key === ',') {
    if (props.allowDecimal) return
    e.preventDefault()
    return
  }
  e.preventDefault()
}

// Sanitizes typed or pasted values (including locale commas) and forces DOM sync when characters are stripped.
function onInput(e: Event) {
  touched.value = true
  const el = e.target as HTMLInputElement
  const cleaned = normalizeNumericText(el.value, props.allowDecimal, props.allowNegative)
  rawText.value = cleaned
  if (el.value !== cleaned) {
    el.value = cleaned
  }
  emit('update:modelValue', cleaned)
}
</script>

<template>
  <div>
    <input
      :id="id"
      :value="rawText"
      type="text"
      :inputmode="allowDecimal ? 'decimal' : 'numeric'"
      :placeholder="placeholder"
      :disabled="disabled"
      :required="required"
      class="h-10 w-full rounded-lg border px-3 font-mono text-xs tabular-nums text-white disabled:opacity-50 sm:h-9"
      :class="[
        inputClass || 'bg-slate-950',
        externalError || (touched && validationError)
          ? 'border-rose-500 focus:border-rose-400'
          : 'border-slate-700 focus:border-amber-500',
      ]"
      @keydown="onKeyDown"
      @input="onInput"
      @blur="touched = true; emit('blur')"
    />
    <p v-if="!hideError && (externalError || (touched && validationError))" role="alert" class="mt-1 text-[11px] text-rose-400">
      {{ externalError || validationError }}
    </p>
  </div>
</template>
