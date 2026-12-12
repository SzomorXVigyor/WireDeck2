<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Trash2, X } from 'lucide-vue-next'

const { t } = useI18n()

const props = defineProps<{
  open: boolean
  title: string
  itemName: string
  description?: string
  confirmLabel?: string
  requireConfirmText?: string
  confirmInputLabel?: string
}>()

const emit = defineEmits<{
  close: []
  confirm: []
}>()

const uid = useId()
const titleId = `wd-delete-title-${uid}`
const inputId = `wd-delete-input-${uid}`
const typedText = ref('')
const modalRef = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)
const cancelBtnRef = ref<HTMLButtonElement | null>(null)
let previouslyFocused: HTMLElement | null = null

const requiresTyping = computed(() => Boolean(props.requireConfirmText && props.requireConfirmText.length > 0))
const canConfirm = computed(() => {
  if (!requiresTyping.value) return true
  return typedText.value.trim() === props.requireConfirmText
})

watch(
  () => props.open,
  async (isOpen) => {
    typedText.value = ''
    if (isOpen) {
      previouslyFocused = document.activeElement as HTMLElement | null
      await nextTick()
      if (requiresTyping.value) {
        inputEl.value?.focus()
      } else {
        cancelBtnRef.value?.focus()
      }
    } else if (previouslyFocused) {
      previouslyFocused.focus()
      previouslyFocused = null
    }
  },
)

function handleConfirm() {
  if (!canConfirm.value) return
  emit('confirm')
}

function onKeydown(e: KeyboardEvent) {
  if (!props.open) return
  if (e.key === 'Escape') {
    emit('close')
    return
  }
  if (e.key === 'Tab' && modalRef.value) {
    const focusables = Array.from(
      modalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null)
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
}

onMounted(() => document.addEventListener('keydown', onKeydown))
onUnmounted(() => document.removeEventListener('keydown', onKeydown))
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="safe-top safe-bottom safe-x fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <div class="w-full max-w-sm px-4 py-4">
        <div
          ref="modalRef"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <div class="flex min-w-0 items-center gap-3">
              <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-500/15 text-rose-400" aria-hidden="true">
                <Trash2 class="h-4 w-4" />
              </div>
              <h3 :id="titleId" class="truncate text-sm font-semibold text-white">{{ title }}</h3>
            </div>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
              @click="emit('close')"
            >
              <X class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <form class="flex min-h-0 flex-1 flex-col" @submit.prevent="handleConfirm">
            <div class="min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4 text-xs leading-relaxed text-slate-300">
              <p>{{ t('common.deleteModal.confirmQuestion') }}</p>
              <p class="break-words rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 font-semibold text-white">
                {{ itemName }}
              </p>
              <p class="text-slate-400">
                {{ description || t('common.deleteModal.cannotBeUndone') }}
              </p>

              <div v-if="requiresTyping" class="space-y-1.5 pt-1">
                <label :for="inputId" class="block text-[11px] text-slate-300">
                  {{ confirmInputLabel || t('common.deleteModal.typeToContinue') }}:
                  <code class="ml-1 rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">{{ requireConfirmText }}</code>
                </label>
                <input
                  :id="inputId"
                  ref="inputEl"
                  v-model="typedText"
                  type="text"
                  autocomplete="off"
                  spellcheck="false"
                  :placeholder="requireConfirmText"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-xs text-white placeholder:text-slate-600 focus:border-rose-400 sm:h-9"
                />
              </div>
            </div>

            <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
              <button
                ref="cancelBtnRef"
                type="button"
                class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-700 sm:h-9"
                @click="emit('close')"
              >
                {{ t('common.actions.cancel') }}
              </button>
              <button
                type="submit"
                :disabled="!canConfirm"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-rose-600 px-4 text-xs font-semibold leading-none text-white transition hover:bg-rose-500 disabled:opacity-40 sm:h-9"
              >
                {{ confirmLabel || t('common.actions.delete') }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>
  </Teleport>
</template>
