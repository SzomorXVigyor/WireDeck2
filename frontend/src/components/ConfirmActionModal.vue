<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Power } from 'lucide-vue-next'
import BaseModal from './BaseModal.vue'

const { t } = useI18n()

type ActionTone = 'warning' | 'danger' | 'success' | 'primary'

/** A question waiting for the user's yes; `run` is what happens after it. */
export interface PendingConfirmAction {
  title: string
  itemName: string
  description: string
  confirmLabel: string
  tone: ActionTone
  run: () => Promise<void>
}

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

const cancelBtnRef = ref<HTMLButtonElement | null>(null)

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
</script>

<template>
  <BaseModal :open="open" :title="title" card :busy="busy" :initial-focus-ref="cancelBtnRef" @close="emit('close')">
    <template #header-icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl" :class="toneConfig.iconBox" aria-hidden="true">
        <AlertTriangle v-if="toneConfig.useAlertIcon" class="h-4 w-4" />
        <Power v-else class="h-4 w-4" />
      </div>
    </template>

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
  </BaseModal>
</template>
