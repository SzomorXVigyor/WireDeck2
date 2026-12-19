<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { VncTarget } from '../../../types/vnc'
import { firstError, validateIpAddress, validatePort, validateRequiredText } from '../../../utils/validation'
import BaseModal from '../../../components/BaseModal.vue'
import HostIpInput from '../../../components/HostIpInput.vue'
import NumericTextInput from '../../../components/NumericTextInput.vue'

const props = defineProps<{
  open: boolean
  siteId: string
  target: VncTarget | null
  hostPlaceholder: string
}>()

const emit = defineEmits<{
  close: []
  saved: []
}>()

const toast = useToastStore()
const { t } = useI18n()

const nameInputRef = ref<HTMLInputElement | null>(null)
const formName = ref('')
const formHost = ref('')
const formPort = ref('5900')
const formPassword = ref('')
const formClearPassword = ref(false)
const formReadOnly = ref(false)
const formActive = ref(true)
const formSubmitted = ref(false)
const formTouched = ref<Record<string, boolean>>({})
const saving = ref(false)

const isEditing = computed(() => Boolean(props.target))

const formErrors = computed(() => ({
  name: validateRequiredText(formName.value, t('siteAdmin.vncTargets.modal.displayName'), { min: 1, max: 100 }),
  host: validateIpAddress(formHost.value, t('siteAdmin.vncTargets.modal.hostIp')),
  port: validatePort(formPort.value, t('siteAdmin.vncTargets.modal.port')),
}))

function showFormErr(field: 'name' | 'host' | 'port'): string | null {
  return formSubmitted.value || formTouched.value[field] ? formErrors.value[field] : null
}

watch(
  () => [props.open, props.target] as const,
  ([isOpen, target]) => {
    if (!isOpen) return
    if (target) {
      formName.value = target.name
      formHost.value = target.host || ''
      formPort.value = String(target.port ?? 5900)
      formPassword.value = ''
      formClearPassword.value = false
      formReadOnly.value = target.accessMode === 'VIEW_ONLY' || Boolean(target.viewOnly)
      formActive.value = target.isActive
    } else {
      formName.value = ''
      formHost.value = ''
      formPort.value = '5900'
      formPassword.value = ''
      formClearPassword.value = false
      formReadOnly.value = false
      formActive.value = true
    }
    formSubmitted.value = false
    formTouched.value = {}
  },
  { immediate: true },
)

async function saveTarget() {
  formSubmitted.value = true
  const vErr = firstError(formErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  saving.value = true
  const accessMode = formReadOnly.value ? 'VIEW_ONLY' : 'INTERACTIVE'
  try {
    if (props.target) {
      await apiRequest(`/api/v1/vnc/sites/${props.siteId}/operator/targets/${props.target.id}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: formName.value.trim(),
          host: formHost.value.trim(),
          port: Number(formPort.value),
          accessMode,
          isActive: formActive.value,
          clearPassword: formClearPassword.value,
          ...(formPassword.value ? { password: formPassword.value } : {}),
        }),
      })
      toast.success(t('siteAdmin.vncTargets.toasts.updatedSuccess', { name: formName.value.trim() }))
    } else {
      await apiRequest(`/api/v1/vnc/sites/${props.siteId}/operator/targets`, {
        method: 'POST',
        body: JSON.stringify({
          name: formName.value.trim(),
          host: formHost.value.trim(),
          port: Number(formPort.value),
          accessMode,
          ...(formPassword.value ? { password: formPassword.value } : {}),
        }),
      })
      toast.success(t('siteAdmin.vncTargets.toasts.addedSuccess', { name: formName.value.trim() }))
    }
    emit('saved')
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.vncTargets.toasts.saveFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    :title="isEditing ? t('siteAdmin.vncTargets.modal.editTitle') : t('siteAdmin.vncTargets.modal.addTitle')"
    max-width="md"
    :busy="saving"
    :initial-focus-ref="nameInputRef"
    @close="emit('close')"
  >
    <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="saveTarget">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
        <div>
          <label for="vnc-target-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.vncTargets.modal.displayName') }}
          </label>
          <input
            id="vnc-target-name"
            ref="nameInputRef"
            v-model="formName"
            :placeholder="t('siteAdmin.vncTargets.modal.displayNamePlaceholder')"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
            :class="showFormErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
            @blur="formTouched.name = true"
          />
          <p v-if="showFormErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showFormErr('name') }}</p>
        </div>
        <div class="grid gap-3 sm:grid-cols-3">
          <div class="sm:col-span-2">
            <label for="vnc-target-host" class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.vncTargets.modal.hostIpLabel') }}
            </label>
            <HostIpInput
              id="vnc-target-host"
              v-model="formHost"
              :site-id="siteId"
              :placeholder="hostPlaceholder"
              :invalid="!!showFormErr('host')"
              @blur="formTouched.host = true"
            />
            <p v-if="showFormErr('host')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showFormErr('host') }}</p>
          </div>
          <div>
            <label for="vnc-target-port" class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.vncTargets.modal.port') }}
            </label>
            <NumericTextInput
              id="vnc-target-port"
              v-model="formPort"
              :min="1"
              :max="65535"
              required
              placeholder="5900"
              :external-error="showFormErr('port')"
              @blur="formTouched.port = true"
            />
          </div>
        </div>
        <div>
          <label for="vnc-target-password" class="mb-1 block text-xs text-slate-400">
            {{
              isEditing
                ? t('siteAdmin.vncTargets.modal.passwordEditLabel')
                : t('siteAdmin.vncTargets.modal.passwordAddLabel')
            }}
          </label>
          <input
            id="vnc-target-password"
            v-model="formPassword"
            type="password"
            autocomplete="new-password"
            class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-sm text-white focus:border-amber-500 sm:h-9"
          />
        </div>
        <div class="flex flex-wrap gap-x-4 gap-y-2 text-xs text-slate-300">
          <label class="inline-flex items-center gap-1.5">
            <input v-model="formReadOnly" type="checkbox" class="h-4 w-4 rounded border-slate-600 accent-amber-500" />
            {{ t('siteAdmin.vncTargets.modal.readOnly') }}
          </label>
          <template v-if="isEditing">
            <label class="inline-flex items-center gap-1.5">
              <input v-model="formActive" type="checkbox" class="h-4 w-4 rounded border-slate-600 accent-amber-500" />
              {{ t('siteAdmin.vncTargets.modal.active') }}
            </label>
            <label class="inline-flex items-center gap-1.5">
              <input v-model="formClearPassword" type="checkbox" class="h-4 w-4 rounded border-slate-600 accent-amber-500" />
              {{ t('siteAdmin.vncTargets.modal.removeStoredPassword') }}
            </label>
          </template>
        </div>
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
          :disabled="saving"
          class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9"
        >
          {{ saving ? t('common.actions.saving') : t('siteAdmin.vncTargets.modal.saveButton') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
