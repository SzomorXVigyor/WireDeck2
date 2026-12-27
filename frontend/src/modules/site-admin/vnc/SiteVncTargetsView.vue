<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronUp, Edit3, Eye, GripVertical, KeyRound, Monitor, Plus, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { VncTarget } from '../../../types/vnc'
import { subnetPlaceholderIp } from '../../../utils/format'
import PageActions from '../../../components/PageActions.vue'
import ListRow from '../../../components/ListRow.vue'
import StatusBadge from '../../../components/StatusBadge.vue'
import DeleteConfirmModal from '../../../components/DeleteConfirmModal.vue'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import VncTargetModal from './VncTargetModal.vue'

const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const hostPlaceholder = computed(() =>
  subnetPlaceholderIp(site.value?.wireguard?.lanSubnets ?? site.value?.lanSubnets),
)

const targets = ref<VncTarget[]>([])
const loading = ref(true)
const loadError = ref<string | null>(null)

// Drag rows on desktop, up/down buttons on mobile to reorder targets
const draggedTargetId = ref<string | null>(null)
const dragTargetList = ref<VncTarget[] | null>(null)
const orderedTargets = computed(() => dragTargetList.value ?? targets.value)
const targetPag = usePagination(orderedTargets)

const showModal = ref(false)
const editingTarget = ref<VncTarget | null>(null)
const deleteTarget = ref<VncTarget | null>(null)

async function loadData() {
  loading.value = true
  loadError.value = null
  try {
    const tRes = await apiRequest<{ targets: VncTarget[] }>(`/api/v1/vnc/sites/${siteId.value}/operator/targets`)
    targets.value = tRes.targets || []
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('siteAdmin.vncTargets.toasts.loadFailed')
    toast.error(err, t('siteAdmin.vncTargets.toasts.loadFailed'))
  } finally {
    loading.value = false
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

function openCreate() {
  editingTarget.value = null
  showModal.value = true
}

function openEdit(target: VncTarget) {
  editingTarget.value = target
  showModal.value = true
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

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadData()
})
watch(siteId, loadData)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="wd-page-head">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.vncTargets.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.vncTargets.subtitle') }}
        </p>
      </div>
      <PageActions>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          @click="openCreate"
        >
          <Plus class="h-4 w-4" aria-hidden="true" />
          {{ t('siteAdmin.vncTargets.addButton') }}
        </button>
      </PageActions>
    </div>

    <div
      v-if="loadError && targets.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <span>{{ loadError }}</span>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadData"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <!-- Targets Table & Mobile Cards -->
    <section class="wd-list">
      <div v-if="loading && targets.length === 0" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 3" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-44 rounded bg-slate-800" />
            <div class="h-3 w-32 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-20 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile Cards -->
        <div class="wd-rows md:hidden">
          <ListRow v-for="(item, idx) in targetPag.paginatedItems.value" :key="item.id" :title="item.name">
            <template #meta>
              <span class="truncate font-mono">{{ item.host }}:{{ item.port }}</span>
              <span v-if="item.accessMode === 'VIEW_ONLY' || item.viewOnly" class="shrink-0 text-amber-300">{{ t('siteAdmin.vncTargets.readOnly') }}</span>
            </template>
            <template #aside>
              <StatusBadge v-if="!item.isActive" status="DISABLED" />
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('siteAdmin.vncTargets.table.endpoint') }}</dt>
                <dd class="font-mono">{{ item.host }}:{{ item.port }}</dd>
              </div>
              <div>
                <dt>{{ t('siteAdmin.vncTargets.table.auth') }}</dt>
                <dd>{{ item.hasPassword ? t('siteAdmin.vncTargets.passwordSet') : t('siteAdmin.vncTargets.noStoredPassword') }}</dd>
              </div>
              <div>
                <dt>{{ t('siteAdmin.vncTargets.table.status') }}</dt>
                <dd><StatusBadge :status="item.isActive ? 'ACTIVE' : 'DISABLED'" /></dd>
              </div>
            </dl>
            <template #actions>
              <div class="grid grid-cols-2 gap-2">
                <button
                  type="button"
                  class="wd-sheet-btn"
                  data-keep-open
                  :disabled="targetPag.startIndex.value + idx === 0"
                  @click="moveTarget(item.id, -1)"
                >
                  <ChevronUp class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.moveUp') }}
                </button>
                <button
                  type="button"
                  class="wd-sheet-btn"
                  data-keep-open
                  :disabled="targetPag.startIndex.value + idx === targets.length - 1"
                  @click="moveTarget(item.id, 1)"
                >
                  <ChevronDown class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.moveDown') }}
                </button>
              </div>
              <button type="button" class="wd-sheet-btn" @click="openEdit(item)">
                <Edit3 class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.edit') }}
              </button>
              <button type="button" class="wd-sheet-btn wd-sheet-btn-danger" @click="removeTarget(item)">
                <Trash2 class="h-4 w-4" aria-hidden="true" /> {{ t('common.actions.delete') }}
              </button>
            </template>
          </ListRow>
          <p v-if="targets.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.vncTargets.emptyTargets') }}
          </p>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="w-8 py-2 pl-3 pr-0"><span class="sr-only">{{ t('siteAdmin.vncTargets.table.order') }}</span></th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.vncTargets.table.name') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.vncTargets.table.endpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.vncTargets.table.auth') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.vncTargets.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('siteAdmin.vncTargets.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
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
                  <GripVertical class="h-3.5 w-3.5" :class="draggedTargetId === item.id ? 'cursor-grabbing' : 'cursor-grab'" aria-hidden="true" />
                </td>
                <td class="max-w-[260px] px-4 py-3 font-medium text-white">
                  <span class="inline-flex max-w-full items-center gap-2">
                    <Monitor class="h-3.5 w-3.5 shrink-0 text-emerald-400" aria-hidden="true" />
                    <span class="truncate" :title="item.name">{{ item.name }}</span>
                    <span
                      v-if="item.accessMode === 'VIEW_ONLY' || item.viewOnly"
                      class="inline-flex shrink-0 items-center gap-1 text-xs text-amber-300"
                    >
                      <Eye class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.readOnly') }}
                    </span>
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono tabular-nums text-slate-300">{{ item.host }}:{{ item.port }}</td>
                <td class="whitespace-nowrap px-4 py-3">
                  <span
                    v-if="item.hasPassword"
                    class="inline-flex items-center gap-1 text-xs text-emerald-300"
                  >
                    <KeyRound class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.passwordSet') }}
                  </span>
                  <span v-else class="text-slate-500">{{ t('siteAdmin.vncTargets.noPassword') }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3"><StatusBadge :status="item.isActive ? 'ACTIVE' : 'DISABLED'" /></td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="wd-actions">
                    <button
                      type="button"
                      class="wd-act"
                      @click="openEdit(item)"
                    >
                      <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.vncTargets.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.vncTargets.deleteAria')"
                      class="wd-act wd-act-danger"
                      @click="removeTarget(item)"
                    >
                      <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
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
      </template>
    </section>

    <VncTargetModal
      :open="showModal"
      :site-id="siteId"
      :target="editingTarget"
      :host-placeholder="hostPlaceholder"
      @close="showModal = false"
      @saved="loadData"
    />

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
