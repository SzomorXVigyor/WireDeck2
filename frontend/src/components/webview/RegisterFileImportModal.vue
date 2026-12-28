<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Upload } from 'lucide-vue-next'
import { apiRequest, formatErrorMessage, mayHaveBeenSaved } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type {
  RegisterFileImportResult,
  RegisterImportFormat,
  RegisterMapping,
  WebviewDevice,
} from '../../types/webview'
import BaseModal from '../BaseModal.vue'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'

const MAX_FILE_BYTES = 2 * 1024 * 1024

const props = defineProps<{
  open: boolean
  siteId: string
  devices: WebviewDevice[]
  onImported?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const toast = useToastStore()

const formats = ref<RegisterImportFormat[]>([])
const loadingFormats = ref(false)
const selectedDeviceId = ref('')
const selectedFormatId = ref('')
const fileInputRef = ref<HTMLInputElement | null>(null)
const fileName = ref('')
const fileContent = ref('')
const isDragging = ref(false)

const preview = ref<RegisterFileImportResult | null>(null)
const previewLoading = ref(false)
const previewError = ref<string | null>(null)
const importing = ref(false)

let previewSeq = 0
/** The import of the current preview was sent without a clear answer: it may or may not have gone through. */
let unconfirmedImport = false

const deviceOptions = computed<SelectOption<string>[]>(() =>
  props.devices.map((d) => ({ value: d.id, label: `${d.name} (${d.host}:${d.port})` })),
)

const selectedDevice = computed(
  () => props.devices.find((d) => d.id === selectedDeviceId.value) ?? null,
)

const compatibleFormats = computed(() => {
  const proto = selectedDevice.value?.protocol
  if (!proto) return formats.value
  return formats.value.filter((f) => !f.protocol || f.protocol === proto)
})

const formatOptions = computed<SelectOption<string>[]>(() =>
  compatibleFormats.value.map((f) => ({ value: f.id, label: f.name })),
)

const activeFormat = computed(
  () => compatibleFormats.value.find((f) => f.id === selectedFormatId.value) ?? null,
)

const acceptedExtensions = computed(() => {
  const exts = activeFormat.value?.extensions ?? []
  return exts.length > 0 ? exts.join(',') : '.txt,.csv'
})

const canImport = computed(
  () =>
    !importing.value &&
    !previewLoading.value &&
    Boolean(selectedDeviceId.value) &&
    Boolean(selectedFormatId.value) &&
    Boolean(preview.value) &&
    (preview.value?.totalParsed ?? 0) > 0 &&
    !preview.value?.exceedsQuota,
)

async function loadFormats() {
  if (!props.siteId) return
  loadingFormats.value = true
  try {
    const res = await apiRequest<{ formats: RegisterImportFormat[] }>(
      `/api/v1/webview/sites/${props.siteId}/operator/mappings/import-formats`,
    )
    formats.value = res.formats || []
    syncSelectedFormat()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.fileImport.loadFormatsFailed'))
  } finally {
    loadingFormats.value = false
  }
}

function syncSelectedFormat() {
  if (compatibleFormats.value.some((f) => f.id === selectedFormatId.value)) {
    return
  }
  selectedFormatId.value = compatibleFormats.value[0]?.id || ''
}

function clearFile() {
  fileName.value = ''
  fileContent.value = ''
  preview.value = null
  previewError.value = null
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
  }
}

function decodeFileBuffer(buf: ArrayBuffer): string {
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(buf)
  } catch {
    return new TextDecoder('windows-1252').decode(buf)
  }
}

async function handleSelectedFile(file: File | null) {
  if (!file) return
  if (file.size === 0) {
    previewError.value = t('siteAdmin.webviewManage.registers.fileImport.emptyFile')
    preview.value = null
    return
  }
  if (file.size > MAX_FILE_BYTES) {
    previewError.value = t('siteAdmin.webviewManage.registers.fileImport.fileTooLarge')
    preview.value = null
    return
  }
  try {
    const buf = await file.arrayBuffer()
    fileName.value = file.name
    fileContent.value = decodeFileBuffer(buf)
    await runPreview()
  } catch (err) {
    previewError.value =
      err instanceof Error
        ? err.message
        : t('siteAdmin.webviewManage.registers.fileImport.readFailed')
    preview.value = null
  }
}

function onFileInputChange(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0] ?? null
  input.value = ''
  void handleSelectedFile(file)
}

function onDrop(e: DragEvent) {
  isDragging.value = false
  const file = e.dataTransfer?.files?.[0] ?? null
  void handleSelectedFile(file)
}

async function runPreview() {
  if (!props.open || !selectedDeviceId.value || !selectedFormatId.value || !fileContent.value) {
    preview.value = null
    previewError.value = null
    return
  }
  const reqId = ++previewSeq
  unconfirmedImport = false
  previewLoading.value = true
  previewError.value = null
  try {
    const res = await apiRequest<RegisterFileImportResult>(
      `/api/v1/webview/sites/${props.siteId}/operator/mappings/import`,
      {
        method: 'POST',
        body: JSON.stringify({
          deviceId: selectedDeviceId.value,
          format: selectedFormatId.value,
          content: fileContent.value,
          dryRun: true,
        }),
      },
    )
    if (reqId !== previewSeq) return
    preview.value = res
  } catch (err) {
    if (reqId !== previewSeq) return
    preview.value = null
    previewError.value = formatErrorMessage(err, t('siteAdmin.webviewManage.registers.fileImport.parseFailed'))
  } finally {
    if (reqId === previewSeq) {
      previewLoading.value = false
    }
  }
}

/** An import is saved as a whole, under names that were free in the preview: all of them exist, or none does. */
async function findUnconfirmedImport(): Promise<RegisterFileImportResult | null> {
  if (!unconfirmedImport || !preview.value) return null
  const { mappings } = await apiRequest<{ mappings: RegisterMapping[] }>(
    `/api/v1/webview/sites/${props.siteId}/operator/mappings`,
  )
  const names = new Set(mappings.filter((m) => m.deviceId === selectedDeviceId.value).map((m) => m.name))
  const { items } = preview.value
  return items.every((i) => names.has(i.name)) ? { ...preview.value, importedCount: items.length } : null
}

async function submitImport() {
  if (!canImport.value) return
  importing.value = true
  try {
    let res = await findUnconfirmedImport()
    if (!res) {
      unconfirmedImport = true
      res = await apiRequest<RegisterFileImportResult>(
        `/api/v1/webview/sites/${props.siteId}/operator/mappings/import`,
        {
          method: 'POST',
          body: JSON.stringify({
            deviceId: selectedDeviceId.value,
            format: selectedFormatId.value,
            content: fileContent.value,
            dryRun: false,
          }),
        },
      ).catch(async (err: unknown) => {
        if (!mayHaveBeenSaved(err)) unconfirmedImport = false
        const imported = await findUnconfirmedImport().catch(() => null)
        if (!imported) throw err
        return imported
      })
    }
    if (res.renamedCount > 0) {
      toast.success(
        t('siteAdmin.webviewManage.registers.fileImport.importedWithRenamedToast', {
          count: res.importedCount,
          renamed: res.renamedCount,
        }),
      )
    } else {
      toast.success(
        t('siteAdmin.webviewManage.registers.fileImport.importedToast', {
          count: res.importedCount,
        }),
      )
    }
    void props.onImported?.()
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.fileImport.importFailed'))
  } finally {
    importing.value = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    clearFile()
    selectedDeviceId.value = props.devices[0]?.id || ''
    if (formats.value.length === 0) {
      void loadFormats()
    } else {
      syncSelectedFormat()
    }
  },
)

watch(selectedDeviceId, () => {
  syncSelectedFormat()
  if (fileContent.value) {
    void runPreview()
  }
})

watch(selectedFormatId, () => {
  if (fileContent.value) {
    void runPreview()
  }
})
</script>

<template>
  <BaseModal
    :open="open"
    :title="t('siteAdmin.webviewManage.registers.fileImport.title')"
    :busy="importing"
    max-width="2xl"
    @close="emit('close')"
  >
    <template #subtitle>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('siteAdmin.webviewManage.registers.fileImport.subtitle') }}
      </p>
    </template>

    <div class="flex min-h-0 flex-1 flex-col">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.registers.fileImport.deviceLabel') }}
            </label>
            <CustomSelect
              v-model="selectedDeviceId"
              :options="deviceOptions"
              :disabled="importing || devices.length === 0"
              :aria-label="t('siteAdmin.webviewManage.registers.fileImport.deviceLabel')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.registers.fileImport.formatLabel') }}
            </label>
            <CustomSelect
              v-model="selectedFormatId"
              :options="formatOptions"
              :disabled="importing || loadingFormats || formatOptions.length === 0"
              :aria-label="t('siteAdmin.webviewManage.registers.fileImport.formatLabel')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
        </div>

        <input
          ref="fileInputRef"
          type="file"
          :accept="acceptedExtensions"
          class="sr-only"
          @change="onFileInputChange"
        />

        <!-- File Picker / Dropzone (hidden after upload) -->
        <div v-if="!fileName">
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.registers.fileImport.fileLabel') }}
          </label>
          <div
            class="flex flex-col items-center justify-center rounded-xl border border-dashed px-4 py-5 text-center transition"
            :class="
              isDragging
                ? 'border-amber-400 bg-amber-500/10'
                : 'border-slate-700 bg-slate-950/60 hover:border-slate-600'
            "
            @dragover.prevent="isDragging = true"
            @dragleave.prevent="isDragging = false"
            @drop.prevent="onDrop"
          >
            <Upload class="h-5 w-5 text-slate-400" aria-hidden="true" />
            <p class="mt-2 text-xs font-medium text-slate-200">
              {{ t('siteAdmin.webviewManage.registers.fileImport.dropPrompt') }}
            </p>
            <p class="mt-0.5 text-[11px] text-slate-500">
              {{ t('siteAdmin.webviewManage.registers.fileImport.supportedExt', { extensions: acceptedExtensions }) }}
            </p>
            <button
              type="button"
              :disabled="importing || !selectedFormatId"
              class="mt-3 inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9"
              @click="fileInputRef?.click()"
            >
              <Upload class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('siteAdmin.webviewManage.registers.fileImport.chooseFile') }}
            </button>
          </div>
        </div>

        <!-- Preview Loading -->
        <div v-if="previewLoading" class="space-y-2 py-2">
          <div v-for="i in 3" :key="i" class="h-10 animate-pulse rounded-lg border border-slate-800 bg-slate-950/60" />
        </div>

        <!-- Parse / Validation Error -->
        <div
          v-else-if="previewError"
          role="alert"
          class="flex items-start gap-2.5 rounded-lg border border-rose-500/40 bg-rose-500/10 p-3.5 text-xs text-rose-200"
        >
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <span class="break-words">{{ previewError }}</span>
        </div>

        <!-- Preview Summary & Table -->
        <template v-else-if="preview">
          <div class="flex flex-wrap items-center gap-2 text-[11px]">
            <span class="rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1 font-mono tabular-nums text-slate-200">
              {{ t('siteAdmin.webviewManage.registers.fileImport.summaryRegisters', { count: preview.totalParsed }) }}
            </span>
            <span
              v-if="preview.renamedCount > 0"
              class="rounded-md border border-amber-500/40 bg-amber-500/15 px-2.5 py-1 font-mono tabular-nums text-amber-200"
            >
              {{ t('siteAdmin.webviewManage.registers.fileImport.summaryRenamed', { count: preview.renamedCount }) }}
            </span>
            <span
              v-if="preview.skippedCount > 0"
              class="rounded-md border border-slate-800 bg-slate-950 px-2.5 py-1 font-mono tabular-nums text-slate-400"
            >
              {{ t('siteAdmin.webviewManage.registers.fileImport.summarySkipped', { count: preview.skippedCount }) }}
            </span>
            <span
              class="ml-auto rounded-md border px-2.5 py-1 font-mono tabular-nums"
              :class="
                preview.exceedsQuota
                  ? 'border-rose-500/40 bg-rose-500/15 text-rose-200'
                  : 'border-slate-800 bg-slate-950 text-slate-400'
              "
            >
              {{ t('siteAdmin.webviewManage.registers.fileImport.summaryQuota', { remaining: preview.remainingQuota }) }}
            </span>
          </div>

          <div
            v-if="preview.exceedsQuota"
            role="alert"
            class="flex items-start gap-2.5 rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-200"
          >
            <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
            <span>
              {{
                t('siteAdmin.webviewManage.registers.fileImport.quotaExceeded', {
                  count: preview.totalParsed,
                  remaining: preview.remainingQuota,
                })
              }}
            </span>
          </div>

          <div
            v-if="preview.warnings && preview.warnings.length > 0"
            class="space-y-1 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-200"
          >
            <p v-for="(w, idx) in preview.warnings" :key="idx" class="break-words">{{ w }}</p>
          </div>

          <div v-if="preview.items.length > 0" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-950/60">
            <div class="max-h-72 overflow-auto">
              <table class="w-full text-left text-xs">
                <thead class="sticky top-0 border-b border-slate-800 bg-slate-900 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-3 py-2 font-medium">
                      {{ t('siteAdmin.webviewManage.registers.table.name') }}
                    </th>
                    <th class="whitespace-nowrap px-3 py-2 font-medium">
                      {{ t('siteAdmin.webviewManage.registers.fileImport.colAddress') }}
                    </th>
                    <th class="whitespace-nowrap px-3 py-2 font-medium">
                      {{ t('siteAdmin.webviewManage.registers.fileImport.colType') }}
                    </th>
                    <th class="whitespace-nowrap px-3 py-2 font-medium">
                      {{ t('siteAdmin.webviewManage.registers.fileImport.colUnitScale') }}
                    </th>
                    <th class="whitespace-nowrap px-3 py-2 text-right font-medium">
                      {{ t('siteAdmin.webviewManage.registers.table.access') }}
                    </th>
                  </tr>
                </thead>
                <tbody class="wd-rows">
                  <tr v-for="(item, idx) in preview.items" :key="`${item.line}-${idx}`">
                    <td class="max-w-[200px] px-3 py-2">
                      <p class="truncate font-medium text-white" :title="item.name">{{ item.name }}</p>
                      <p v-if="item.renamed" class="truncate text-[10px] text-amber-300">
                        {{ t('siteAdmin.webviewManage.registers.fileImport.renamedFrom', { name: item.originalName }) }}
                      </p>
                    </td>
                    <td class="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-slate-300">
                      {{ t('siteAdmin.webviewManage.registers.unitTag', { id: item.protocolAttributes.slaveAddress }) }} | @ {{ item.protocolAttributes.registerAddress }}
                    </td>
                    <td class="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-slate-300">
                      {{ item.protocolAttributes.dataType }}/{{ item.protocolAttributes.wordOrder }}
                    </td>
                    <td class="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-sky-300">
                      <template v-if="item.protocolAttributes.unit || item.protocolAttributes.precision !== undefined">
                        {{ item.protocolAttributes.unit || '' }}{{ item.protocolAttributes.unit && item.protocolAttributes.precision !== undefined ? ' ' : '' }}{{ item.protocolAttributes.precision !== undefined ? `10^${-item.protocolAttributes.precision}` : '' }}
                      </template>
                      <span v-else class="text-slate-600">-</span>
                    </td>
                    <td class="whitespace-nowrap px-3 py-2 text-right font-mono text-[11px] text-slate-400">
                      {{ item.protocolAttributes.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </template>
      </div>

      <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <button
            v-if="fileName"
            type="button"
            :disabled="importing"
            class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9 sm:w-auto"
            @click="fileInputRef?.click()"
          >
            <Upload class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('siteAdmin.webviewManage.registers.fileImport.changeFile') }}
          </button>
        </div>
        <div class="flex flex-col-reverse gap-2 sm:flex-row sm:items-center">
          <button
            type="button"
            :disabled="importing"
            class="inline-flex h-10 w-full items-center justify-center rounded-lg border border-slate-700 px-4 text-xs font-medium text-slate-300 transition hover:bg-slate-800 disabled:opacity-50 sm:h-9 sm:w-auto"
            @click="emit('close')"
          >
            {{ t('common.actions.cancel') }}
          </button>
          <button
            type="button"
            :disabled="!canImport"
            class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9 sm:w-auto"
            @click="submitImport"
          >
            <Upload class="h-3.5 w-3.5" aria-hidden="true" />
            {{
              importing
                ? t('siteAdmin.webviewManage.registers.fileImport.importing')
                : t('siteAdmin.webviewManage.registers.fileImport.importButton', {
                    count: preview?.totalParsed ?? 0,
                  })
            }}
          </button>
        </div>
      </div>
    </div>
  </BaseModal>
</template>
