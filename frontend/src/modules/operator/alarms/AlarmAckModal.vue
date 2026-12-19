<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { AlarmEvent } from '../../../types/webview'
import BaseModal from '../../../components/BaseModal.vue'
import { eventCurrentValue, eventMaxDelta, formatAlarmDelta, formatAlarmNumber } from './formatters'

const props = defineProps<{
  open: boolean
  target: AlarmEvent | null
}>()

const emit = defineEmits<{
  close: []
  acknowledged: [updated: AlarmEvent]
}>()

const { t } = useI18n()
const toast = useToastStore()

const ackNote = ref('')
const ackSubmitting = ref(false)
const ackNoteInputRef = ref<HTMLTextAreaElement | null>(null)

watch(
  () => [props.open, props.target] as const,
  ([isOpen, target]) => {
    if (isOpen && target) {
      ackNote.value = target.ackNote || ''
    }
  },
  { immediate: true },
)

async function submitAck() {
  if (!props.target) return
  ackSubmitting.value = true
  try {
    const updated = await apiRequest<AlarmEvent>(
      `/api/v1/webview/sites/${props.target.siteId}/alarms/${props.target.id}/ack`,
      {
        method: 'POST',
        body: JSON.stringify({ note: ackNote.value.trim() }),
      },
    )
    toast.success(t('operator.alarms.ackSuccess'))
    emit('acknowledged', updated)
    emit('close')
  } catch (err) {
    toast.error(err, t('operator.alarms.ackError'))
  } finally {
    ackSubmitting.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open && Boolean(target)"
    :title="t('operator.alarms.ackModal.title')"
    max-width="md"
    :busy="ackSubmitting"
    :initial-focus-ref="ackNoteInputRef"
    @close="emit('close')"
  >
    <form v-if="target" class="flex min-h-0 flex-1 flex-col" @submit.prevent="submitAck">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
        <div class="space-y-1.5 rounded-lg border border-slate-800 bg-slate-950/60 p-3 text-xs">
          <p class="break-words font-medium text-white">{{ target.ruleName }}</p>
          <p class="break-words text-slate-400">
            {{ target.siteName }} / {{ target.registerName }}
          </p>
          <div class="flex items-start justify-between gap-3 pt-0.5 font-mono text-[11px]">
            <div class="min-w-0 space-y-0.5">
              <p class="text-slate-200">
                <span class="font-sans text-[10px] text-slate-500">{{ t('operator.alarms.triggered') }}: </span>
                {{ formatAlarmNumber(target.triggeredValue, target.unit) }}
              </p>
              <p v-if="target.state === 'ACTIVE'" class="font-semibold text-white">
                <span class="font-sans text-[10px] font-normal text-slate-500">{{ t('operator.alarms.current') }}: </span>
                {{ formatAlarmNumber(eventCurrentValue(target), target.unit) }}
              </p>
              <p v-else-if="target.clearedValue !== undefined" class="text-emerald-300">
                <span class="font-sans text-[10px] text-slate-500">{{ t('operator.alarms.cleared') }}: </span>
                {{ formatAlarmNumber(target.clearedValue, target.unit) }}
              </p>
            </div>
            <div class="shrink-0 text-right">
              <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.maxDelta') }}</span>
              <span
                class="font-semibold"
                :class="target.state === 'ACTIVE' ? 'text-rose-300' : 'text-slate-300'"
              >
                {{ formatAlarmDelta(eventMaxDelta(target), target.unit) }}
              </span>
            </div>
          </div>
        </div>

        <div>
          <label for="ack-note-input" class="mb-1 block text-xs text-slate-400">{{ t('operator.alarms.ackModal.noteLabel') }}</label>
          <textarea
            id="ack-note-input"
            ref="ackNoteInputRef"
            v-model="ackNote"
            rows="3"
            maxlength="500"
            :placeholder="t('operator.alarms.ackModal.notePlaceholder')"
            class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-sky-500 focus:outline-none"
          />
        </div>

        <p class="text-[11px] text-slate-500">
          {{ t('operator.alarms.ackModal.hint') }}
        </p>
      </div>

      <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5 sm:px-6">
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 transition hover:bg-slate-800 sm:h-9"
          @click="emit('close')"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <button
          type="submit"
          :disabled="ackSubmitting"
          class="inline-flex h-10 items-center justify-center rounded-lg bg-sky-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-sky-400 disabled:opacity-40 sm:h-9"
        >
          {{ ackSubmitting ? t('common.actions.saving') : t('operator.alarms.ackModal.confirm') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
