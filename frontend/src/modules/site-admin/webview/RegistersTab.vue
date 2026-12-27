<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, Edit3, Play, Plus, Trash2, Upload } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type {
  ModbusAccessMode,
  ModbusDataType,
  ModbusFunctionCode,
  ModbusWordOrder,
  RegisterMapping,
  TelemetrySample,
  WebviewDevice,
} from '../../../types/webview'
import { clampPrecision } from '../../../utils/precision'
import {
  firstError,
  validateIntegerRange,
  validateOptionalText,
  validateRequiredText,
} from '../../../utils/validation'
import BaseModal from '../../../components/BaseModal.vue'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import NumericTextInput from '../../../components/NumericTextInput.vue'
import RegisterFileImportModal from '../../../components/webview/RegisterFileImportModal.vue'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  devices: WebviewDevice[]
  mappings: RegisterMapping[]
  deviceMap: Record<string, WebviewDevice>
  maxRegisters?: number
  testResults: Record<string, TelemetrySample>
  onReload?: () => void | Promise<void>
  onTestResult?: (mappingId: string, sample: TelemetrySample) => void
}>()

const emit = defineEmits<{
  'open-import': [entity: 'mappings']
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const FC_OPTIONS: SelectOption<ModbusFunctionCode>[] = [
  { value: 'READ_HOLDING', label: 'FC03 Holding' },
  { value: 'READ_INPUT', label: 'FC04 Input' },
  { value: 'READ_COIL', label: 'FC01 Coil' },
  { value: 'READ_DISCRETE', label: 'FC02 Discrete' },
]

const DATA_TYPE_OPTIONS: SelectOption<ModbusDataType>[] = [
  { value: 'BOOL', label: 'BOOL' },
  { value: 'UINT16', label: 'UINT16' },
  { value: 'INT16', label: 'INT16' },
  { value: 'UINT32', label: 'UINT32' },
  { value: 'INT32', label: 'INT32' },
  { value: 'FLOAT32', label: 'FLOAT32' },
]

const WORD_ORDER_OPTIONS: SelectOption<ModbusWordOrder>[] = [
  { value: 'BIG', label: 'BIG' },
  { value: 'LITTLE', label: 'LITTLE' },
]

const ACCESS_OPTIONS = computed<SelectOption<ModbusAccessMode>[]>(() => [
  { value: 'READ', label: t('siteAdmin.webviewManage.options.accessRead') },
  { value: 'READ_WRITE', label: t('siteAdmin.webviewManage.options.accessReadWrite') },
])

const deviceSelectOptions = computed<SelectOption<string>[]>(() =>
  props.devices.map((d) => ({ value: d.id, label: `${d.name} (${d.protocol})` })),
)

const mappingsPag = usePagination(() => props.mappings)
const testingId = ref<string | null>(null)
const fileImportOpen = ref(false)

const regModalOpen = ref(false)
const editingRegId = ref<string | null>(null)
const regDeviceId = ref('')
const regName = ref('')
const regActive = ref(true)
const regSlave = ref('1')
const regFC = ref<ModbusFunctionCode>('READ_HOLDING')
const regAddr = ref('0')
const regDataType = ref<ModbusDataType>('UINT16')
const regWordOrder = ref<ModbusWordOrder>('BIG')
const regAccess = ref<ModbusAccessMode>('READ')
const regUnit = ref('')
const regPrecision = ref('')
const regSubmitted = ref(false)
const regTouched = ref<Record<string, boolean>>({})

const selectedRegDevice = computed(() => props.devices.find((d) => d.id === regDeviceId.value) ?? null)

const regErrors = computed(() => ({
  deviceId: regDeviceId.value ? null : t('siteAdmin.webviewManage.registers.modal.deviceRequired'),
  name: validateRequiredText(regName.value, t('siteAdmin.webviewManage.registers.modal.nameField'), { min: 1, max: 100 }),
  slave: validateIntegerRange(regSlave.value, t('siteAdmin.webviewManage.registers.modal.slaveAddressField'), 0, 255, { required: true }),
  addr: validateIntegerRange(regAddr.value, t('siteAdmin.webviewManage.registers.modal.registerAddressField'), 0, 65535, { required: true }),
  unit: validateOptionalText(regUnit.value, t('siteAdmin.webviewManage.registers.modal.unitField'), 32),
  precision: validateIntegerRange(regPrecision.value, t('siteAdmin.webviewManage.registers.modal.precisionField'), -5, 5, { required: false }),
}))

function showRegErr(field: 'deviceId' | 'name' | 'slave' | 'addr' | 'unit' | 'precision'): string | null {
  return regSubmitted.value || regTouched.value[field] ? regErrors.value[field] : null
}

function openCreateRegister() {
  editingRegId.value = null
  regDeviceId.value = props.devices[0]?.id || ''
  regName.value = ''
  regActive.value = true
  regSlave.value = '1'
  regFC.value = 'READ_HOLDING'
  regAddr.value = '0'
  regDataType.value = 'UINT16'
  regWordOrder.value = 'BIG'
  regAccess.value = 'READ'
  regUnit.value = ''
  regPrecision.value = ''
  regSubmitted.value = false
  regTouched.value = {}
  regModalOpen.value = true
}

function openEditRegister(m: RegisterMapping) {
  editingRegId.value = m.id
  regDeviceId.value = m.deviceId || ''
  regName.value = m.name
  regActive.value = m.isActive
  const a = m.protocolAttributes
  regSlave.value = String(a?.slaveAddress ?? 1)
  regFC.value = (a?.functionCode as ModbusFunctionCode) || 'READ_HOLDING'
  regAddr.value = String(a?.registerAddress ?? 0)
  regDataType.value = (a?.dataType as ModbusDataType) || 'UINT16'
  regWordOrder.value = (a?.wordOrder as ModbusWordOrder) || 'BIG'
  regAccess.value = (a?.accessMode as ModbusAccessMode) || 'READ'
  regUnit.value = typeof a?.unit === 'string' ? a.unit : ''
  regPrecision.value = a?.precision !== undefined && a?.precision !== null ? String(clampPrecision(a.precision)) : ''
  regSubmitted.value = false
  regTouched.value = {}
  regModalOpen.value = true
}

async function saveRegister() {
  regSubmitted.value = true
  const vErr = firstError(regErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const attrs: Record<string, unknown> = {
    slaveAddress: Number(regSlave.value),
    functionCode: regFC.value,
    registerAddress: Number(regAddr.value),
    dataType: regFC.value === 'READ_COIL' || regFC.value === 'READ_DISCRETE' ? 'BOOL' : regDataType.value,
    wordOrder: regWordOrder.value,
    accessMode: regFC.value === 'READ_DISCRETE' || regFC.value === 'READ_INPUT' ? 'READ' : regAccess.value,
  }
  if (regUnit.value.trim() !== '') {
    attrs.unit = regUnit.value.trim()
  }
  if (regPrecision.value.trim() !== '') {
    attrs.precision = clampPrecision(regPrecision.value)
  }
  try {
    if (editingRegId.value) {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/mappings/${editingRegId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          deviceId: regDeviceId.value,
          name: regName.value.trim(),
          protocolAttributes: attrs,
          isActive: regActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.registers.toasts.updated', { name: regName.value.trim() }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/mappings`, {
        method: 'POST',
        body: JSON.stringify({
          deviceId: regDeviceId.value,
          name: regName.value.trim(),
          protocolAttributes: attrs,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.registers.toasts.added', { name: regName.value.trim() }))
    }
    regModalOpen.value = false
    void props.onReload?.()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.toasts.saveFailed'))
  }
}

function confirmDeleteRegister(m: RegisterMapping) {
  const title = props.isSubSite
    ? t('siteAdmin.webviewManage.registers.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.registers.deleteModal.siteTitle')
  const description = props.isSubSite
    ? t('siteAdmin.webviewManage.registers.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.registers.deleteModal.siteDesc')
  emit('request-delete', {
    title,
    itemName: m.name,
    description,
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/mappings/${m.id}`, { method: 'DELETE' })
        toast.success(
          props.isSubSite
            ? t('siteAdmin.webviewManage.registers.toasts.removedSubSite', { name: m.name })
            : t('siteAdmin.webviewManage.registers.toasts.deleted', { name: m.name }),
        )
        void props.onReload?.()
      } catch (err) {
        toast.error(
          err,
          props.isSubSite
            ? t('siteAdmin.webviewManage.registers.toasts.removeFailed')
            : t('siteAdmin.webviewManage.registers.toasts.deleteFailed'),
        )
      }
    },
  })
}

async function testRead(m: RegisterMapping) {
  testingId.value = m.id
  try {
    const sample = await apiRequest<TelemetrySample>(
      `/api/v1/webview/sites/${props.siteId}/operator/mappings/${m.id}/test-read`,
      { method: 'POST' },
    )
    props.onTestResult?.(m.id, sample)
    if (sample.quality !== 'GOOD' && sample.error) {
      toast.warning(`${m.name}: ${sample.error}`, t('siteAdmin.webviewManage.registers.toasts.testReadFailedTitle'))
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.toasts.testReadFailed'))
  } finally {
    testingId.value = null
  }
}
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.registers.title') }}</h2>
          <span
            v-if="!isSubSite && maxRegisters !== undefined"
            class="inline-flex rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
            :class="
              mappings.length >= maxRegisters
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                : 'border-slate-700 bg-slate-900/70 text-slate-300'
            "
          >
            {{ t('siteAdmin.webviewManage.registers.limitBadge', { used: mappings.length, max: maxRegisters }) }}
          </span>
        </div>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.registers.subtitle') }}
        </p>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
          @click="emit('open-import', 'mappings')"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
        </button>
        <button
          type="button"
          :disabled="devices.length === 0 || (!isSubSite && maxRegisters !== undefined && mappings.length >= maxRegisters)"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-semibold text-slate-200 transition hover:bg-slate-700 disabled:opacity-40 sm:h-9"
          @click="fileImportOpen = true"
        >
          <Upload class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.registers.importFileButton') }}
        </button>
        <button
          type="button"
          :disabled="devices.length === 0 || (!isSubSite && maxRegisters !== undefined && mappings.length >= maxRegisters)"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
          @click="openCreateRegister"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.registers.addButton') }}
        </button>
      </div>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile / Tablet Cards (< xl) -->
      <div class="divide-y divide-slate-800/70 xl:hidden">
        <div v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="p-4 text-xs">
          <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-4">
            <div class="min-w-0 flex-1 space-y-2">
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0">
                  <p class="truncate text-sm font-semibold text-white" :title="m.name">{{ m.name }}</p>
                  <p class="truncate text-[11px] text-slate-400">{{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}</p>
                </div>
                <span class="shrink-0 rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300">
                  {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
                </span>
              </div>

              <div class="space-y-1 border-t border-slate-800/60 pt-2 font-mono text-[11px] text-slate-300">
                <p class="break-words">
                  unit {{ m.protocolAttributes?.slaveAddress ?? 1 }} |
                  {{ m.protocolAttributes?.functionCode }} @ {{ m.protocolAttributes?.registerAddress }}
                  [{{ m.protocolAttributes?.dataType }}/{{ m.protocolAttributes?.wordOrder || 'BIG' }}]
                  <span
                    v-if="m.protocolAttributes?.unit || m.protocolAttributes?.precision !== undefined"
                    class="ml-1.5 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-sky-300"
                  >
                    {{ m.protocolAttributes?.unit || '' }}{{ m.protocolAttributes?.unit && m.protocolAttributes?.precision !== undefined ? ' ' : '' }}{{ m.protocolAttributes?.precision !== undefined ? `10^${-m.protocolAttributes.precision}` : '' }}
                  </span>
                </p>
                <p v-if="testResults[m.id]">
                  <span v-if="testResults[m.id]?.quality === 'GOOD'" class="text-emerald-300">
                    {{ t('siteAdmin.webviewManage.registers.testPrefix', { value: testResults[m.id].value }) }}
                  </span>
                  <span v-else class="break-words text-rose-300">
                    {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                  </span>
                </p>
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-2">
              <button
                type="button"
                :disabled="testingId === m.id"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 disabled:opacity-40 md:h-8 md:flex-initial"
                @click="testRead(m)"
              >
                <Play class="h-3 w-3" aria-hidden="true" />
                {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
              </button>
              <button
                type="button"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:h-8 md:flex-initial"
                @click="openEditRegister(m)"
              >
                <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 md:h-8 md:w-8"
                @click="confirmDeleteRegister(m)"
              >
                <Trash2 class="h-4 w-4 md:h-3.5 md:w-3.5" />
              </button>
            </div>
          </div>
        </div>
        <div v-if="mappings.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('siteAdmin.webviewManage.registers.empty') }}
        </div>
      </div>

      <!-- Desktop Table (xl+) -->
      <div class="hidden overflow-x-auto xl:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.name') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.device') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.protocolAttributes') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.access') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.liveTest') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.registers.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="hover:bg-slate-800/30">
              <td class="max-w-[220px] px-3.5 py-3 font-medium text-white">
                <span class="block truncate" :title="m.name">{{ m.name }}</span>
              </td>
              <td class="max-w-[160px] px-3.5 py-3 text-slate-300">
                <span class="block truncate" :title="(m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-'">
                  {{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}
                </span>
              </td>
              <td class="px-3.5 py-3 font-mono text-slate-300">
                unit {{ m.protocolAttributes?.slaveAddress ?? 1 }} |
                {{ m.protocolAttributes?.functionCode }} @ {{ m.protocolAttributes?.registerAddress }}
                [{{ m.protocolAttributes?.dataType }}/{{ m.protocolAttributes?.wordOrder || 'BIG' }}]
                <span
                  v-if="m.protocolAttributes?.unit || m.protocolAttributes?.precision !== undefined"
                  class="ml-1.5 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-sky-300"
                >
                  {{ m.protocolAttributes?.unit || '' }}{{ m.protocolAttributes?.unit && m.protocolAttributes?.precision !== undefined ? ' ' : '' }}{{ m.protocolAttributes?.precision !== undefined ? `10^${-m.protocolAttributes.precision}` : '' }}
                </span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-400">
                {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
              </td>
              <td class="max-w-[200px] px-3.5 py-3 font-mono">
                <span v-if="testResults[m.id]?.quality === 'GOOD'" class="block truncate text-emerald-300" :title="String(testResults[m.id].value)">
                  {{ testResults[m.id].value }}
                </span>
                <span v-else-if="testResults[m.id]" class="block truncate text-rose-300" :title="testResults[m.id].error">
                  {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                </span>
                <span v-else class="text-slate-600">-</span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    :disabled="testingId === m.id"
                    class="inline-flex h-7 items-center gap-1 rounded border border-sky-500/40 bg-sky-500/15 px-2.5 text-[11px] text-sky-200 transition hover:bg-sky-500/25 disabled:opacity-40"
                    @click="testRead(m)"
                  >
                    <Play class="h-3 w-3" aria-hidden="true" />
                    {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
                  </button>
                  <button
                    type="button"
                    class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    @click="openEditRegister(m)"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </button>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
                    @click="confirmDeleteRegister(m)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="mappings.length === 0">
              <td colspan="6" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.registers.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="mappingsPag.page.value"
        v-model:page-size="mappingsPag.pageSize.value"
        :total-items="mappingsPag.totalItems.value"
      />
    </div>

    <!-- MODAL: CREATE / EDIT REGISTER -->
    <BaseModal
      :open="regModalOpen"
      :title="editingRegId ? t('siteAdmin.webviewManage.registers.modal.editTitle') : t('siteAdmin.webviewManage.registers.modal.addTitle')"
      max-width="xl"
      @close="regModalOpen = false"
    >
      <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="saveRegister">
        <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
          <div class="grid items-end gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.deviceLabel') }}</label>
              <CustomSelect
                v-model="regDeviceId"
                :options="deviceSelectOptions"
                :invalid="Boolean(showRegErr('deviceId'))"
                :aria-label="t('siteAdmin.webviewManage.registers.modal.deviceAria')"
                trigger-class="min-h-[40px] sm:min-h-[36px]"
              />
              <p v-if="showRegErr('deviceId')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('deviceId') }}</p>
            </div>
            <div>
              <label for="register-name-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.nameLabel') }}</label>
              <input
                id="register-name-input"
                v-model="regName"
                :placeholder="t('siteAdmin.webviewManage.registers.modal.namePlaceholder')"
                class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
                :class="showRegErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                @blur="regTouched.name = true"
              />
              <p v-if="showRegErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('name') }}</p>
            </div>
          </div>

          <!-- Dynamic Protocol Section: MODBUS_TCP -->
          <div v-if="!selectedRegDevice || selectedRegDevice.protocol === 'MODBUS_TCP'" class="space-y-3 rounded-xl border border-slate-800 bg-slate-950/60 p-4">
            <p class="text-[11px] font-semibold uppercase tracking-wider text-amber-300">
              {{ t('siteAdmin.webviewManage.registers.modal.modbusSectionTitle') }}
            </p>
            <div class="grid items-end gap-3 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.slaveAddressLabel') }}</label>
                <NumericTextInput
                  v-model="regSlave"
                  :min="0"
                  :max="255"
                  required
                  placeholder="1"
                  input-class="h-10 bg-slate-900 sm:h-9"
                  :external-error="showRegErr('slave')"
                  @blur="regTouched.slave = true"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.functionCodeLabel') }}</label>
                <CustomSelect
                  v-model="regFC"
                  :options="FC_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.functionCodeAria')"
                  trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.registerAddressLabel') }}</label>
                <NumericTextInput
                  v-model="regAddr"
                  :min="0"
                  :max="65535"
                  required
                  placeholder="0"
                  input-class="h-10 bg-slate-900 sm:h-9"
                  :external-error="showRegErr('addr')"
                  @blur="regTouched.addr = true"
                />
              </div>
            </div>

            <div class="grid items-end gap-3 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.dataTypeLabel') }}</label>
                <CustomSelect
                  v-model="regDataType"
                  :options="DATA_TYPE_OPTIONS"
                  :disabled="regFC === 'READ_COIL' || regFC === 'READ_DISCRETE'"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.dataTypeAria')"
                  trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.wordOrderLabel') }}</label>
                <CustomSelect
                  v-model="regWordOrder"
                  :options="WORD_ORDER_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.wordOrderAria')"
                  trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.accessLabel') }}</label>
                <CustomSelect
                  v-model="regAccess"
                  :options="ACCESS_OPTIONS"
                  :disabled="regFC === 'READ_DISCRETE' || regFC === 'READ_INPUT'"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.accessAria')"
                  trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                />
              </div>
            </div>

            <div class="grid items-end gap-3 border-t border-slate-800 pt-3 sm:grid-cols-2">
              <div>
                <label for="register-unit-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.unitLabel') }}</label>
                <input
                  id="register-unit-input"
                  v-model="regUnit"
                  maxlength="32"
                  :placeholder="t('siteAdmin.widgetEditor.unitPlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-900 px-3 text-xs text-white sm:h-9"
                  :class="showRegErr('unit') ? 'border-rose-500' : 'border-slate-700 focus:border-amber-500'"
                  @blur="regTouched.unit = true"
                />
                <p v-if="showRegErr('unit')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('unit') }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.precisionLabel') }}</label>
                <NumericTextInput
                  v-model="regPrecision"
                  :min="-5"
                  :max="5"
                  allow-negative
                  placeholder="0"
                  input-class="h-10 bg-slate-900 sm:h-9"
                  :external-error="showRegErr('precision')"
                  @blur="regTouched.precision = true"
                />
              </div>
            </div>
          </div>

          <label v-if="editingRegId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
            <input v-model="regActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>
        </div>

        <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
            @click="regModalOpen = false"
          >
            {{ t('common.actions.cancel') }}
          </button>
          <button
            type="submit"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          >
            {{ t('siteAdmin.webviewManage.registers.modal.saveButton') }}
          </button>
        </div>
      </form>
    </BaseModal>

    <RegisterFileImportModal
      :open="fileImportOpen"
      :site-id="siteId"
      :devices="devices"
      :on-imported="onReload"
      @close="fileImportOpen = false"
    />
  </div>
</template>
