<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronUp, Edit3, Eye, GripVertical, KeyRound, Monitor, Plus, Trash2, X } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import { useLocaleStore } from '../../stores/locale'
import type { VncSession, VncTarget } from '../../types/vnc'
import { subnetPlaceholderIp } from '../../utils/format'
import { firstError, validateIpAddress, validatePort, validateRequiredText } from '../../utils/validation'
import StatusBadge from '../../components/StatusBadge.vue'
import NumericTextInput from '../../components/NumericTextInput.vue'
import HostIpInput from '../../components/HostIpInput.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()
const localeStore = useLocaleStore()
const { t } = useI18n()
const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const hostPlaceholder = computed(() =>
  subnetPlaceholderIp(site.value?.wireguard?.lanSubnets ?? site.value?.lanSubnets),
)

const targets = ref<VncTarget[]>([])
const sessions = ref<VncSession[]>([])

// Drag rows on desktop, up/down buttons on mobile to reorder targets
const draggedTargetId = ref<string | null>(null)
const dragTargetList = ref<VncTarget[] | null>(null)
const orderedTargets = computed(() => dragTargetList.value ?? targets.value)
const targetPag = usePagination(orderedTargets)
const sessionPag = usePagination(sessions)

// Create / Edit modal state
const showModal = ref(false)
const editingId = ref<string | null>(null)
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
const deleteTarget = ref<VncTarget | null>(null)

const formErrors = computed(() => ({
  name: validateRequiredText(formName.value, t('siteAdmin.vncTargets.modal.displayName'), { min: 1, max: 100 }),
  host: validateIpAddress(formHost.value, t('siteAdmin.vncTargets.modal.hostIp')),
  port: validatePort(formPort.value, t('siteAdmin.vncTargets.modal.port')),
}))

function showFormErr(field: 'name' | 'host' | 'port'): string | null {
  return formSubmitted.value || formTouched.value[field] ? formErrors.value[field] : null
}

async function loadData() {
  try {
    const [tRes, sRes] = await Promise.all([
      apiRequest<{ targets: VncTarget[] }>(`/api/v1/vnc/sites/${siteId.value}/operator/targets`),
      apiRequest<{ sessions: VncSession[] }>(`/api/v1/vnc/sites/${siteId.value}/operator/sessions`),
    ])
    targets.value = tRes.targets || []
    sessions.value = sRes.sessions || []
  } catch (err) {
    toast.error(err, t('siteAdmin.vncTargets.toasts.loadFailed'))
  }
}

async function saveOrder(next: VncTarget[]) {
  if (next.every((target, i) => target.id === targets.value[i]?.id)) return
  targets.value = next
  try {
    await apiRequest(`/api/v1/vnc/sites/${siteId.value}/operator/targets/reorder`, {
      method: 'POST',
      body: JSON.stringify({ targetIds: next.map((target) => target.id) }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.vncTargets.toasts.reorderFailed'))
    await loadData()
  }
}

function onTargetDragStart(e: DragEvent, id: string) {
  draggedTargetId.value = id
  dragTargetList.value = [...targets.value]
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', id)
  }
}

function onTargetDragOver(overId: string) {
  const list = dragTargetList.value
  if (!list || !draggedTargetId.value || draggedTargetId.value === overId) return
  const from = list.findIndex((target) => target.id === draggedTargetId.value)
  const to = list.findIndex((target) => target.id === overId)
  if (from === -1 || to === -1) return
  const next = [...list]
  next.splice(to, 0, ...next.splice(from, 1))
  dragTargetList.value = next
}

function finishTargetDrag() {
  const next = dragTargetList.value
  draggedTargetId.value = null
  dragTargetList.value = null
  if (next) void saveOrder(next)
}

function moveTarget(id: string, dir: -1 | 1) {
  const from = targets.value.findIndex((target) => target.id === id)
  const to = from + dir
  if (from === -1 || to < 0 || to >= targets.value.length) return
  const next = [...targets.value]
  next.splice(to, 0, ...next.splice(from, 1))
  void saveOrder(next)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && showModal.value) {
    showModal.value = false
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadData()
})
onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})
watch(siteId, loadData)

function openCreate() {
  editingId.value = null
  formName.value = ''
  formHost.value = ''
  formPort.value = '5900'
  formPassword.value = ''
  formClearPassword.value = false
  formReadOnly.value = false
  formActive.value = true
  formSubmitted.value = false
  formTouched.value = {}
  showModal.value = true
}

function openEdit(target: VncTarget) {
  editingId.value = target.id
  formName.value = target.name
  formHost.value = target.host || ''
  formPort.value = String(target.port ?? 5900)
  formPassword.value = ''
  formClearPassword.value = false
  formReadOnly.value = target.accessMode === 'VIEW_ONLY' || Boolean(target.viewOnly)
  formActive.value = target.isActive
  formSubmitted.value = false
  formTouched.value = {}
  showModal.value = true
}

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
    if (editingId.value) {
      await apiRequest(`/api/v1/vnc/sites/${siteId.value}/operator/targets/${editingId.value}`, {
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
      await apiRequest(`/api/v1/vnc/sites/${siteId.value}/operator/targets`, {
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
    showModal.value = false
    await loadData()
  } catch (err) {
    toast.error(err, t('siteAdmin.vncTargets.toasts.saveFailed'))
  } finally {
    saving.value = false
  }
}

function removeTarget(target: VncTarget) {
  deleteTarget.value = target
}

async function confirmRemoveTarget() {
  const target = deleteTarget.value
  deleteTarget.value = null
  if (!target) return
  try {
    await apiRequest(`/api/v1/vnc/sites/${siteId.value}/operator/targets/${target.id}`, {
      method: 'DELETE',
    })
    toast.success(t('siteAdmin.vncTargets.toasts.deletedSuccess', { name: target.name }))
    await loadData()
  } catch (err) {
    toast.error(err, t('siteAdmin.vncTargets.toasts.deleteFailed'))
  }
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(2)} MB`
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.vncTargets.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.vncTargets.subtitle') }}
        </p>
      </div>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:self-auto"
        @click="openCreate"
      >
        <Plus class="h-4 w-4" />
        {{ t('siteAdmin.vncTargets.addButton') }}
      </button>
    </div>

    <!-- Targets Table & Mobile Cards -->
    <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="(item, idx) in targetPag.paginatedItems.value" :key="item.id" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <p class="flex items-center gap-2 text-sm font-semibold text-white">
                <Monitor class="h-4 w-4 shrink-0 text-emerald-400" />
                <span class="truncate">{{ item.name }}</span>
              </p>
              <p class="mt-0.5 font-mono text-slate-400">{{ item.host }}:{{ item.port }}</p>
            </div>
            <StatusBadge :status="item.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              v-if="item.accessMode === 'VIEW_ONLY' || item.viewOnly"
              class="inline-flex items-center gap-1 rounded bg-amber-500/15 px-2 py-0.5 text-[11px] text-amber-300"
            >
              <Eye class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.readOnly') }}
            </span>
            <span
              v-if="item.hasPassword"
              class="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300"
            >
              <KeyRound class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.passwordSet') }}
            </span>
            <span v-else class="text-slate-500">{{ t('siteAdmin.vncTargets.noStoredPassword') }}</span>
          </div>
          <div class="flex items-center gap-2 pt-0.5">
            <button
              type="button"
              :aria-label="t('siteAdmin.vncTargets.moveUp')"
              class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 disabled:opacity-30"
              :disabled="targetPag.startIndex.value + idx === 0"
              @click="moveTarget(item.id, -1)"
            >
              <ChevronUp class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              :aria-label="t('siteAdmin.vncTargets.moveDown')"
              class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 disabled:opacity-30"
              :disabled="targetPag.startIndex.value + idx === targets.length - 1"
              @click="moveTarget(item.id, 1)"
            >
              <ChevronDown class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
              @click="openEdit(item)"
            >
              <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.edit') }}
            </button>
            <button
              type="button"
              :aria-label="t('siteAdmin.vncTargets.deleteAria')"
              class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
              @click="removeTarget(item)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
        <div v-if="targets.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('siteAdmin.vncTargets.emptyTargets') }}
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="w-8 py-3 pl-3 pr-0"><span class="sr-only">{{ t('siteAdmin.vncTargets.table.order') }}</span></th>
              <th class="px-4 py-3">{{ t('siteAdmin.vncTargets.table.name') }}</th>
              <th class="px-4 py-3">{{ t('siteAdmin.vncTargets.table.endpoint') }}</th>
              <th class="px-4 py-3">{{ t('siteAdmin.vncTargets.table.auth') }}</th>
              <th class="px-4 py-3">{{ t('siteAdmin.vncTargets.table.status') }}</th>
              <th class="px-4 py-3 text-right">{{ t('siteAdmin.vncTargets.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr
              v-for="item in targetPag.paginatedItems.value"
              :key="item.id"
              draggable="true"
              class="hover:bg-slate-800/30"
              :class="draggedTargetId === item.id ? 'opacity-40' : ''"
              @dragstart="onTargetDragStart($event, item.id)"
              @dragover.prevent="onTargetDragOver(item.id)"
              @drop.prevent="finishTargetDrag"
              @dragend="finishTargetDrag"
            >
              <td class="py-3 pl-3 pr-0 text-slate-500" :title="t('siteAdmin.vncTargets.dragToReorder')">
                <GripVertical class="h-3.5 w-3.5" :class="draggedTargetId === item.id ? 'cursor-grabbing' : 'cursor-grab'" />
              </td>
              <td class="px-4 py-3 font-medium text-white">
                <span class="inline-flex items-center gap-2">
                  <Monitor class="h-3.5 w-3.5 text-emerald-400" />
                  <span>{{ item.name }}</span>
                  <span
                    v-if="item.accessMode === 'VIEW_ONLY' || item.viewOnly"
                    class="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-300"
                  >
                    <Eye class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.readOnly') }}
                  </span>
                </span>
              </td>
              <td class="px-4 py-3 font-mono text-slate-300">{{ item.host }}:{{ item.port }}</td>
              <td class="px-4 py-3">
                <span
                  v-if="item.hasPassword"
                  class="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300"
                >
                  <KeyRound class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.passwordSet') }}
                </span>
                <span v-else class="text-slate-500">{{ t('siteAdmin.vncTargets.noPassword') }}</span>
              </td>
              <td class="px-4 py-3"><StatusBadge :status="item.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" /></td>
              <td class="px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    @click="openEdit(item)"
                  >
                    <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.vncTargets.edit') }}
                  </button>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.vncTargets.deleteAria')"
                    class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20"
                    @click="removeTarget(item)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="targets.length === 0">
              <td colspan="6" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.vncTargets.emptyTargets') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="targetPag.page.value"
        v-model:page-size="targetPag.pageSize.value"
        :total-items="targetPag.totalItems.value"
      />
    </section>

    <!-- Session Visibility Table & Mobile Cards -->
    <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.vncTargets.sessions.title') }}</h2>
      </div>

      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="space-y-1.5 p-4 text-xs">
          <div class="flex items-center justify-between gap-2">
            <p class="truncate font-medium text-white">{{ s.targetName || s.targetId }}</p>
            <span class="shrink-0 font-mono text-[11px] text-slate-300">{{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}</span>
          </div>
          <p class="font-mono text-[11px] text-slate-400">
            {{ t('siteAdmin.vncTargets.sessions.startedPrefix', { time: new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }) }}
          </p>
          <p class="font-mono text-[11px] text-slate-400">
            {{
              t('siteAdmin.vncTargets.sessions.endedPrefix', {
                time: s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.vncTargets.sessions.open'),
              })
            }}
          </p>
          <p v-if="s.closeReason" class="font-mono text-[11px] text-slate-500">
            {{ t('siteAdmin.vncTargets.sessions.reasonPrefix', { reason: s.closeReason }) }}
          </p>
        </div>
        <div v-if="sessions.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
          {{ t('siteAdmin.vncTargets.sessions.empty') }}
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-5 py-2.5">{{ t('siteAdmin.vncTargets.sessions.target') }}</th>
              <th class="px-4 py-2.5">{{ t('siteAdmin.vncTargets.sessions.started') }}</th>
              <th class="px-4 py-2.5">{{ t('siteAdmin.vncTargets.sessions.ended') }}</th>
              <th class="px-4 py-2.5">{{ t('siteAdmin.vncTargets.sessions.traffic') }}</th>
              <th class="px-5 py-2.5">{{ t('siteAdmin.vncTargets.sessions.closeReason') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="hover:bg-slate-800/30">
              <td class="px-5 py-2.5 text-slate-200">{{ s.targetName || s.targetId }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
                {{ new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }}
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
                {{ s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.vncTargets.sessions.open') }}
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-300">{{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}</td>
              <td class="px-5 py-2.5 font-mono text-slate-400">{{ s.closeReason || '-' }}</td>
            </tr>
            <tr v-if="sessions.length === 0">
              <td colspan="5" class="px-5 py-6 text-center text-slate-500">{{ t('siteAdmin.vncTargets.sessions.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="sessionPag.page.value"
        v-model:page-size="sessionPag.pageSize.value"
        :total-items="sessionPag.totalItems.value"
      />
    </section>

    <!-- Create / Edit Target Modal -->
    <Teleport to="body">
      <div
        v-if="showModal"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="showModal = false"
      >
        <div class="max-h-[90dvh] w-full max-w-md overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6">
          <div class="flex items-center justify-between gap-2">
            <h3 class="text-base font-semibold text-white">
              {{ editingId ? t('siteAdmin.vncTargets.modal.editTitle') : t('siteAdmin.vncTargets.modal.addTitle') }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <form novalidate class="mt-4 space-y-4" @submit.prevent="saveTarget">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.vncTargets.modal.displayName') }}</label>
              <input
                v-model="formName"
                :placeholder="t('siteAdmin.vncTargets.modal.displayNamePlaceholder')"
                class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-sm text-white focus:outline-none"
                :class="showFormErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                @blur="formTouched.name = true"
              />
              <p v-if="showFormErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showFormErr('name') }}</p>
            </div>
            <div class="grid gap-3 sm:grid-cols-3">
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.vncTargets.modal.hostIpLabel') }}</label>
                <HostIpInput
                  v-model="formHost"
                  :site-id="siteId"
                  :placeholder="hostPlaceholder"
                  :invalid="!!showFormErr('host')"
                  @blur="formTouched.host = true"
                />
                <p v-if="showFormErr('host')" class="mt-1 text-[11px] text-rose-400">{{ showFormErr('host') }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.vncTargets.modal.port') }}</label>
                <NumericTextInput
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
              <label class="mb-1 block text-xs text-slate-400">
                {{
                  editingId
                    ? t('siteAdmin.vncTargets.modal.passwordEditLabel')
                    : t('siteAdmin.vncTargets.modal.passwordAddLabel')
                }}
              </label>
              <input v-model="formPassword" type="password" autocomplete="new-password" class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-amber-500 focus:outline-none" />
            </div>
            <div class="flex flex-wrap gap-x-4 gap-y-2 text-xs text-slate-300">
              <label class="inline-flex items-center gap-1.5">
                <input v-model="formReadOnly" type="checkbox" class="rounded border-slate-600 accent-amber-500" />
                {{ t('siteAdmin.vncTargets.modal.readOnly') }}
              </label>
              <template v-if="editingId">
                <label class="inline-flex items-center gap-1.5">
                  <input v-model="formActive" type="checkbox" class="rounded border-slate-600 accent-amber-500" />
                  {{ t('siteAdmin.vncTargets.modal.active') }}
                </label>
                <label class="inline-flex items-center gap-1.5">
                  <input v-model="formClearPassword" type="checkbox" class="rounded border-slate-600 accent-amber-500" />
                  {{ t('siteAdmin.vncTargets.modal.removeStoredPassword') }}
                </label>
              </template>
            </div>
            <div class="flex items-center justify-end gap-2 pt-2">
              <button type="button" class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 hover:bg-slate-800" @click="showModal = false">
                {{ t('common.actions.cancel') }}
              </button>
              <button type="submit" :disabled="saving" class="inline-flex h-9 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 hover:bg-amber-400 disabled:opacity-50">
                {{ saving ? t('common.actions.saving') : t('siteAdmin.vncTargets.modal.saveButton') }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>

    <DeleteConfirmModal
      :open="Boolean(deleteTarget)"
      :title="t('siteAdmin.vncTargets.deleteModal.title')"
      :item-name="deleteTarget?.name || ''"
      :description="t('siteAdmin.vncTargets.deleteModal.description')"
      @close="deleteTarget = null"
      @confirm="confirmRemoveTarget"
    />
  </div>
</template>
