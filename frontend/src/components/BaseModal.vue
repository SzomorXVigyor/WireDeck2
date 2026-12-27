<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from 'lucide-vue-next'
import { useFocusTrap } from '../composables/useFocusTrap'

const { t } = useI18n()

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    subtitle?: string
    closeAriaLabel?: string
    maxWidth?: 'sm' | 'md' | 'lg' | 'xl' | '2xl' | '3xl' | '4xl' | '5xl'
    /** Short confirmation or single input: stays a small centered card on phones instead of filling the screen. */
    card?: boolean
    busy?: boolean
    initialFocusRef?: HTMLElement | null
  }>(),
  {
    subtitle: undefined,
    closeAriaLabel: undefined,
    maxWidth: 'lg',
    card: false,
    busy: false,
    initialFocusRef: null,
  },
)

const emit = defineEmits<{
  close: []
}>()

const titleId = `wd-modal-title-${useId()}`
const panelRef = ref<HTMLElement | null>(null)
const closeBtnRef = ref<HTMLButtonElement | null>(null)
const isOpen = computed(() => props.open)
const initialFocus = computed(() => props.initialFocusRef ?? closeBtnRef.value)

function requestClose() {
  if (props.busy) return
  emit('close')
}

useFocusTrap(isOpen, panelRef, {
  initialFocusRef: initialFocus,
  onEscape: requestClose,
})

const widthClass = computed(() => {
  switch (props.maxWidth) {
    case 'sm':
      return 'sm:max-w-sm'
    case 'md':
      return 'sm:max-w-md'
    case 'lg':
      return 'sm:max-w-lg'
    case 'xl':
      return 'sm:max-w-xl'
    case '2xl':
      return 'sm:max-w-2xl'
    case '3xl':
      return 'sm:max-w-3xl'
    case '4xl':
      return 'sm:max-w-4xl'
    case '5xl':
      return 'sm:max-w-5xl'
  }
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="safe-top safe-bottom safe-x fixed inset-0 z-[60] flex items-center justify-center bg-black/75 backdrop-blur-xs"
      @click.self="requestClose"
    >
      <div :class="card ? 'w-full max-w-sm px-4 py-4' : ['wd-dialog-wrap', widthClass]">
        <div
          ref="panelRef"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          :class="
            card
              ? 'flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl'
              : 'wd-dialog'
          "
        >
          <div class="flex shrink-0 items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
            <div class="flex min-w-0 items-center gap-2.5">
              <slot name="header-icon" />
              <div class="min-w-0">
                <h2 :id="titleId" class="truncate text-sm font-semibold text-white">{{ title }}</h2>
                <slot name="subtitle">
                  <p v-if="subtitle" class="mt-0.5 truncate text-xs text-slate-400">{{ subtitle }}</p>
                </slot>
              </div>
            </div>
            <button
              ref="closeBtnRef"
              type="button"
              :disabled="busy"
              :aria-label="closeAriaLabel || t('common.actions.closeModal')"
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white disabled:opacity-50 sm:h-8 sm:w-8"
              @click="requestClose"
            >
              <X class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <slot />
        </div>
      </div>
    </div>
  </Teleport>
</template>
