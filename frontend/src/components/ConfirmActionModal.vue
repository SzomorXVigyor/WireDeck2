<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Power, X } from 'lucide-vue-next'

const { t } = useI18n()
const titleId = `confirm-action-title-${useId()}`

type ActionTone = 'warning' | 'danger' | 'success' | 'primary'

const props = defineProps<{
  open: boolean
  title: string
  itemName?: string
  description: string
  confirmLabel?: string
  tone?: ActionTone
  busy?: boolean
}>()

const emit = defineEmits<{
  close: []
  confirm: []
}>()

const dialogRef = ref<HTMLElement | null>(null)
const cancelBtnRef = ref<HTMLButtonElement | null>(null)
let previouslyFocused: HTMLElement | null = null

const toneConfig = computed(() => {
  switch (props.tone) {
    case 'danger':
      return {
        iconBox: 'bg-rose-500/15 text-rose-400',
        button: 'bg-rose-600 text-white hover:bg-rose-500',
        useAlertIcon: true,
      }
    case 'success':
      return {
        iconBox: 'bg-emerald-500/15 text-emerald-400',
        button: 'bg-emerald-600 text-white hover:bg-emerald-500',
        useAlertIcon: false,
      }
    case 'primary':
      return {
        iconBox: 'bg-indigo-500/15 text-indigo-400',
        button: 'bg-indigo-500 text-white hover:bg-indigo-400',
        useAlertIcon: false,
      }
    default:
      return {
        iconBox: 'bg-amber-500/15 text-amber-400',
        button: 'bg-amber-500 text-slate-950 hover:bg-amber-400',
        useAlertIcon: true,
      }
  }
})

watch(
  () => props.open,
  async (isOpen) => {
    if (isOpen) {
      previouslyFocused = document.activeElement as HTMLElement | null
      await nextTick()
      cancelBtnRef.value?.focus()
    } else if (previouslyFocused) {
      previouslyFocused.focus()
      previouslyFocused = null
    }
  },
)

function onKeydown(e: KeyboardEvent) {
  if (!props.open) return
  if (e.key === 'Escape' && !props.busy) {
    e.preventDefault()
    emit('close')
    return
  }
  if (e.key === 'Tab' && dialogRef.value) {
    const focusables = Array.from(
      dialogRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    )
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
      @click.self="!busy && emit('close')"
    >
      <div class="w-full max-w-sm px-4 py-4">
        <div
          ref="dialogRef"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <div class="flex min-w-0 items-center gap-3">
              <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl" :class="toneConfig.iconBox" aria-hidden="true">
                <AlertTriangle v-if="toneConfig.useAlertIcon" class="h-4 w-4" />
                <Power v-else class="h-4 w-4" />
              </div>
              <h2 :id="titleId" class="truncate text-sm font-semibold text-white">{{ title }}</h2>
            </div>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              :disabled="busy"
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white disabled:opacity-40 sm:h-8 sm:w-8"
              @click="emit('close')"
            >
              <X class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <div class="min-h-0 flex-1 space-y-2.5 overflow-y-auto px-5 py-4 text-xs leading-relaxed text-slate-300">
            <p
              v-if="itemName"
              class="break-words rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 font-semibold text-white"
            >
              {{ itemName }}
            </p>
            <p class="text-slate-400">{{ description }}</p>
          </div>

          <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
            <button
              ref="cancelBtnRef"
              type="button"
              :disabled="busy"
              class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-700 disabled:opacity-40 sm:h-9"
              @click="emit('close')"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="button"
              :disabled="busy"
              class="inline-flex h-10 items-center justify-center rounded-lg px-4 text-xs font-semibold leading-none transition disabled:opacity-40 sm:h-9"
              :class="toneConfig.button"
              @click="emit('confirm')"
            >
              {{ busy ? t('common.actions.working') : confirmLabel || t('common.actions.confirm') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
