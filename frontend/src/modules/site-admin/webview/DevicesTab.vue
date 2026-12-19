<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, Edit3, Plus, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { DeviceProtocol, WebviewDevice } from '../../../types/webview'
import {
  firstError,
  validateIpAddress,
  validatePort,
  validateRequiredText,
} from '../../../utils/validation'
import BaseModal from '../../../components/BaseModal.vue'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import HostIpInput from '../../../components/HostIpInput.vue'
import NumericTextInput from '../../../components/NumericTextInput.vue'
import StatusBadge from '../../../components/StatusBadge.vue'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  devices: WebviewDevice[]
  hostPlaceholder: string
  onReload?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  'open-import': [entity: 'devices']
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const PROTOCOL_OPTIONS: SelectOption<DeviceProtocol>[] = [
  { value: 'MODBUS_TCP', label: 'Modbus TCP' },
]

const devicesPag = usePagination(() => props.devices)

const deviceModalOpen = ref(false)
const editingDeviceId = ref<string | null>(null)
const devName = ref('')
const devHost = ref('')
const devPort = ref('502')
const devProto = ref<DeviceProtocol>('MODBUS_TCP')
const devActive = ref(true)
const devSubmitted = ref(false)
const devTouched = ref<Record<string, boolean>>({})

const devErrors = computed(() => ({
  name: validateRequiredText(devName.value, t('siteAdmin.webviewManage.devices.modal.nameField'), { min: 1, max: 100 }),
  host: validateIpAddress(devHost.value, t('siteAdmin.webviewManage.devices.modal.ipField')),
  port: validatePort(devPort.value, t('siteAdmin.webviewManage.devices.modal.portLabel')),
}))

function showDevErr(field: 'name' | 'host' | 'port'): string | null {
  return devSubmitted.value || devTouched.value[field] ? devErrors.value[field] : null
}

function openCreateDevice() {
  editingDeviceId.value = null
  devName.value = ''
  devHost.value = ''
  devPort.value = '502'
  devProto.value = 'MODBUS_TCP'
  devActive.value = true
  devSubmitted.value = false
  devTouched.value = {}
  deviceModalOpen.value = true
}

function openEditDevice(d: WebviewDevice) {
  editingDeviceId.value = d.id
  devName.value = d.name
  devHost.value = d.host
  devPort.value = String(d.port)
  devProto.value = d.protocol
  devActive.value = d.isActive
  devSubmitted.value = false
  devTouched.value = {}
  deviceModalOpen.value = true
}

async function saveDevice() {
  devSubmitted.value = true
  const vErr = firstError(devErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  try {
    if (editingDeviceId.value) {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/devices/${editingDeviceId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: devName.value.trim(),
          host: devHost.value.trim(),
          port: Number(devPort.value),
          protocol: devProto.value,
          isActive: devActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.devices.toasts.updated', { name: devName.value.trim() }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/devices`, {
        method: 'POST',
        body: JSON.stringify({
          name: devName.value.trim(),
          host: devHost.value.trim(),
          port: Number(devPort.value),
          protocol: devProto.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.devices.toasts.added', { name: devName.value.trim() }))
    }
    deviceModalOpen.value = false
    void props.onReload?.()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.devices.toasts.saveFailed'))
  }
}

function confirmDeleteDevice(d: WebviewDevice) {
  const title = props.isSubSite
    ? t('siteAdmin.webviewManage.devices.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.devices.deleteModal.siteTitle')
  const description = props.isSubSite
    ? t('siteAdmin.webviewManage.devices.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.devices.deleteModal.siteDesc')
  emit('request-delete', {
    title,
    itemName: d.name,
    description,
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/devices/${d.id}`, { method: 'DELETE' })
        toast.success(
          props.isSubSite
            ? t('siteAdmin.webviewManage.devices.toasts.removedSubSite', { name: d.name })
            : t('siteAdmin.webviewManage.devices.toasts.deleted', { name: d.name }),
        )
        void props.onReload?.()
      } catch (err) {
        toast.error(
          err,
          props.isSubSite
            ? t('siteAdmin.webviewManage.devices.toasts.removeFailed')
            : t('siteAdmin.webviewManage.devices.toasts.deleteFailed'),
        )
      }
    },
  })
}
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.devices.title') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.devices.subtitle') }}
        </p>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
          @click="emit('open-import', 'devices')"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
        </button>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          @click="openCreateDevice"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.devices.addButton') }}
        </button>
      </div>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile / Tablet Cards (< lg) -->
      <div class="divide-y divide-slate-800/70 lg:hidden">
        <div v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <p class="truncate text-sm font-semibold text-white" :title="d.name">{{ d.name }}</p>
              <p class="mt-0.5 truncate font-mono text-slate-300" :title="`${d.host}:${d.port}`">{{ d.host }}:{{ d.port }}</p>
            </div>
            <StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
          </div>
          <p class="font-mono text-[11px] text-slate-400">{{ d.protocol }}</p>
          <div class="flex items-center gap-2 pt-0.5">
            <button
              type="button"
              class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9 sm:flex-initial"
              @click="openEditDevice(d)"
            >
              <Edit3 class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
            </button>
            <button
              type="button"
              :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
              class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
              @click="confirmDeleteDevice(d)"
            >
              <Trash2 class="h-4 w-4 sm:h-3.5 sm:w-3.5" />
            </button>
          </div>
        </div>
        <div v-if="devices.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('siteAdmin.webviewManage.devices.empty') }}
        </div>
      </div>

      <!-- Desktop Table (lg+) -->
      <div class="hidden overflow-x-auto lg:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.name') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.endpoint') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.protocol') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.status') }}</th>
              <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.devices.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="hover:bg-slate-800/30">
              <td class="max-w-[240px] px-4 py-3 font-medium text-white">
                <span class="block truncate" :title="d.name">{{ d.name }}</span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">{{ d.host }}:{{ d.port }}</td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-400">{{ d.protocol }}</td>
              <td class="whitespace-nowrap px-4 py-3"><StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" /></td>
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    @click="openEditDevice(d)"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </button>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
                    @click="confirmDeleteDevice(d)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="devices.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.devices.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="devicesPag.page.value"
        v-model:page-size="devicesPag.pageSize.value"
        :total-items="devicesPag.totalItems.value"
      />
    </div>

    <!-- MODAL: CREATE / EDIT DEVICE -->
    <BaseModal
      :open="deviceModalOpen"
      :title="editingDeviceId ? t('siteAdmin.webviewManage.devices.modal.editTitle') : t('siteAdmin.webviewManage.devices.modal.addTitle')"
      max-width="md"
      @close="deviceModalOpen = false"
    >
      <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="saveDevice">
        <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
          <div>
            <label for="device-name-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.nameLabel') }}</label>
            <input
              id="device-name-input"
              v-model="devName"
              placeholder="PLC-1"
              class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
              :class="showDevErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
              @blur="devTouched.name = true"
            />
            <p v-if="showDevErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('name') }}</p>
          </div>
          <div class="grid items-end gap-3 sm:grid-cols-3">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.ipLabel') }}</label>
              <HostIpInput
                v-model="devHost"
                :site-id="siteId"
                :placeholder="hostPlaceholder"
                :invalid="!!showDevErr('host')"
                @blur="devTouched.host = true"
              />
              <p v-if="showDevErr('host')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('host') }}</p>
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.portLabel') }}</label>
              <NumericTextInput
                v-model="devPort"
                :min="1"
                :max="65535"
                required
                placeholder="502"
                input-class="h-10 sm:h-9"
                :external-error="showDevErr('port')"
                @blur="devTouched.port = true"
              />
            </div>
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.protocolLabel') }}</label>
            <CustomSelect
              v-model="devProto"
              :options="PROTOCOL_OPTIONS"
              :aria-label="t('siteAdmin.webviewManage.devices.modal.protocolAria')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
          <label v-if="editingDeviceId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
            <input v-model="devActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>
        </div>
        <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
            @click="deviceModalOpen = false"
          >
            {{ t('common.actions.cancel') }}
          </button>
          <button
            type="submit"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          >
            {{ t('siteAdmin.webviewManage.devices.modal.saveButton') }}
          </button>
        </div>
      </form>
    </BaseModal>
  </div>
</template>
