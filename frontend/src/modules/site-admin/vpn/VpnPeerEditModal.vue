<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { VpnPeer } from '../../../types/iam'
import { validateOptionalText, validateRequiredText } from '../../../utils/validation'
import BaseModal from '../../../components/BaseModal.vue'

const props = defineProps<{
  siteId: string
  peer: VpnPeer | null
  peerTypeLabel: string
}>()

const emit = defineEmits<{
  close: []
  saved: [peer: VpnPeer]
}>()

const { t } = useI18n()
const toast = useToastStore()

const nameInputRef = ref<HTMLInputElement | null>(null)
const editName = ref('')
const editNotes = ref('')
const submitted = ref(false)
const saving = ref(false)

const nameErr = computed(() =>
  submitted.value
    ? validateRequiredText(editName.value, t('siteAdmin.vpn.editModal.nameField'), { min: 2, max: 100 })
    : null,
)
const notesErr = computed(() =>
  submitted.value
    ? validateOptionalText(editNotes.value, t('siteAdmin.vpn.editModal.notesField'), 500)
    : null,
)

watch(
  () => props.peer,
  (p) => {
    if (!p) return
    editName.value = p.name
    editNotes.value = p.notes || ''
    submitted.value = false
  },
)

async function save() {
  if (!props.peer || saving.value) return
  submitted.value = true
  const nErr = validateRequiredText(editName.value, t('siteAdmin.vpn.editModal.nameField'), { min: 2, max: 100 })
  const noteErr = validateOptionalText(editNotes.value, t('siteAdmin.vpn.editModal.notesField'), 500)
  if (nErr || noteErr) {
    toast.error(nErr || noteErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  saving.value = true
  try {
    const res = await apiRequest<{ peer: VpnPeer }>(
      `/api/v1/iam/sites/${props.siteId}/operator/vpn/peers/${props.peer.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: editName.value.trim(),
          notes: editNotes.value.trim(),
        }),
      },
    )
    toast.success(t('siteAdmin.vpn.toasts.updated', { name: res.peer.name }))
    emit('saved', res.peer)
  } catch (err) {
    toast.error(err, t('siteAdmin.vpn.toasts.updateFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="Boolean(peer)"
    :title="t('siteAdmin.vpn.editModal.title')"
    :close-aria-label="t('siteAdmin.vpn.editModal.closeAria')"
    :busy="saving"
    :initial-focus-ref="nameInputRef"
    max-width="md"
    @close="emit('close')"
  >
    <template #subtitle>
      <p v-if="peer" class="mt-0.5 truncate font-mono text-[11px] text-slate-400">
        {{ peer.assignedIp }} | {{ peerTypeLabel }}
        <template v-if="peer.wgInterfaceName"> | {{ peer.wgInterfaceName }}</template>
      </p>
    </template>

    <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="save">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
        <div>
          <label for="op-edit-peer-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.vpn.editModal.nameLabel') }}
          </label>
          <input
            id="op-edit-peer-name"
            ref="nameInputRef"
            v-model="editName"
            type="text"
            maxlength="100"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="nameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
          />
          <p v-if="nameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ nameErr }}</p>
        </div>

        <div>
          <label for="op-edit-peer-notes" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.vpn.editModal.notesLabel') }}
          </label>
          <textarea
            id="op-edit-peer-notes"
            v-model="editNotes"
            rows="3"
            maxlength="500"
            :placeholder="t('siteAdmin.vpn.editModal.notesPlaceholder')"
            class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-sm text-white"
            :class="notesErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
          />
          <p v-if="notesErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ notesErr }}</p>
        </div>
      </div>

      <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-end">
        <button
          type="button"
          :disabled="saving"
          class="inline-flex h-10 w-full items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9 sm:w-auto"
          @click="emit('close')"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <button
          type="submit"
          :disabled="saving"
          class="inline-flex h-10 w-full items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9 sm:w-auto"
        >
          {{ saving ? t('siteAdmin.vpn.editModal.saving') : t('common.actions.save') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
