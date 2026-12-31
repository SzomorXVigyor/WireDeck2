<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Download,
  ExternalLink,
  GripVertical,
  LayoutGrid,
  Plus,
  SlidersHorizontal,
  Star,
  Trash2,
} from '@lucide/vue'
import { apiRequest, mayHaveBeenSaved } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type {
  RegisterMapping,
  TileSize,
  WebviewDashboard,
  WebviewDevice,
  WebviewWidget,
} from '../../../types/webview'
import DashboardTileGrid from '../../../components/webview/DashboardTileGrid.vue'
import DashboardOptionsModal, { type DashboardOptionsPayload } from '../../../components/webview/DashboardOptionsModal.vue'
import WidgetEditModal, { type WidgetDraftPayload } from '../../../components/webview/WidgetEditModal.vue'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  devices: WebviewDevice[]
  mappings: RegisterMapping[]
  dashboards: WebviewDashboard[]
  mappingMap: Record<string, RegisterMapping>
  selectedDashId: string
  atLimit: boolean
  maxTiles?: number
  onReload?: () => void | Promise<void>
  onSelectDashId?: (id: string) => void
  onDashboardsReordered?: (ordered: WebviewDashboard[]) => void
  onDashboardWidgetsUpdated?: (dashId: string, widgets: WebviewWidget[]) => void
}>()

const emit = defineEmits<{
  'open-import': [entity: 'dashboards']
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const dashModalOpen = ref(false)
const editingDash = ref<WebviewDashboard | null>(null)
const widgetModalOpen = ref(false)
const editingWidget = ref<WebviewWidget | null>(null)
const savingWidget = ref(false)

// Drag-to-reorder dashboard tabs
const draggedDashId = ref<string | null>(null)
const dragDashList = ref<WebviewDashboard[] | null>(null)

const orderedDashboards = computed(() => dragDashList.value ?? props.dashboards)
const selectedDash = computed(
  () => orderedDashboards.value.find((d) => d.id === props.selectedDashId) ?? orderedDashboards.value[0] ?? null,
)
const renderedWidgets = computed(() => selectedDash.value?.widgets ?? [])
const tilesFull = computed(() => props.maxTiles !== undefined && renderedWidgets.value.length >= props.maxTiles)

function openCreateDashboard() {
  editingDash.value = null
  dashModalOpen.value = true
}

function openEditDashboard(d: WebviewDashboard) {
  editingDash.value = d
  dashModalOpen.value = true
}

function openCreateWidget() {
  // Show what the last try really did before another tile is added.
  if (unconfirmedTile) {
    unconfirmedTile = null
    void props.onReload?.()
  }
  editingWidget.value = null
  widgetModalOpen.value = true
}

function openEditWidget(w: WebviewWidget) {
  editingWidget.value = w
  widgetModalOpen.value = true
}

function onDashDragStart(e: DragEvent, dashId: string) {
  draggedDashId.value = dashId
  dragDashList.value = [...orderedDashboards.value]
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', dashId)
  }
}

function onDashDragOver(targetId: string) {
  if (!draggedDashId.value || draggedDashId.value === targetId || !dragDashList.value) return
  const fromIdx = dragDashList.value.findIndex((d) => d.id === draggedDashId.value)
  const toIdx = dragDashList.value.findIndex((d) => d.id === targetId)
  if (fromIdx === -1 || toIdx === -1) return
  const next = [...dragDashList.value]
  const [moved] = next.splice(fromIdx, 1)
  if (!moved) return
  next.splice(toIdx, 0, moved)
  dragDashList.value = next
}

async function finishDashDrag() {
  const finalOrder = dragDashList.value
  draggedDashId.value = null
  dragDashList.value = null
  if (!finalOrder) return
  const changed =
    finalOrder.length === props.dashboards.length &&
    finalOrder.some((d, i) => d.id !== props.dashboards[i]?.id)
  if (!changed) return
  props.onDashboardsReordered?.(finalOrder)
  try {
    await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/dashboards/reorder`, {
      method: 'POST',
      body: JSON.stringify({ dashboardIds: finalOrder.map((d) => d.id) }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.reorderFailed'))
    void props.onReload?.()
  }
}

async function saveDashboard(payload: DashboardOptionsPayload) {
  try {
    if (editingDash.value) {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/dashboards/${editingDash.value.id}`, {
        method: 'PATCH',
        body: JSON.stringify(
          props.isSubSite
            ? { isDefault: payload.isDefault }
            : {
                name: payload.name,
                isDefault: payload.isDefault,
                pollIntervalMs: payload.pollIntervalMs,
                layout: payload.layout,
              },
        ),
      })
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.updated', { name: payload.name }))
    } else {
      const created = await apiRequest<WebviewDashboard>(`/api/v1/webview/sites/${props.siteId}/operator/dashboards`, {
        method: 'POST',
        body: JSON.stringify({
          name: payload.name,
          isDefault: payload.isDefault,
          pollIntervalMs: payload.pollIntervalMs,
          layout: payload.layout,
        }),
      })
      props.onSelectDashId?.(created.id)
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.created', { name: payload.name }))
    }
    dashModalOpen.value = false
    editingDash.value = null
    void props.onReload?.()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.saveFailed'))
  }
}

function confirmDeleteDashboard(d: WebviewDashboard) {
  emit('request-delete', {
    title: props.isSubSite
      ? t('siteAdmin.webviewManage.dashboards.deleteModal.subSiteTitle')
      : t('siteAdmin.webviewManage.dashboards.deleteModal.title'),
    itemName: d.name,
    description: props.isSubSite
      ? t('siteAdmin.webviewManage.dashboards.deleteModal.subSiteDesc')
      : t('siteAdmin.webviewManage.dashboards.deleteModal.description'),
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/dashboards/${d.id}`, { method: 'DELETE' })
        props.onSelectDashId?.('')
        toast.success(
          props.isSubSite
            ? t('siteAdmin.webviewManage.dashboards.toasts.removedSubSite', { name: d.name })
            : t('siteAdmin.webviewManage.dashboards.toasts.deleted', { name: d.name }),
        )
        void props.onReload?.()
      } catch (err) {
        toast.error(
          err,
          props.isSubSite
            ? t('siteAdmin.webviewManage.dashboards.toasts.removeFailed')
            : t('siteAdmin.webviewManage.dashboards.toasts.deleteFailed'),
        )
      }
    },
  })
}

/** The tile that was sent without a clear answer: the server may or may not have added it. */
let unconfirmedTile: { dashId: string; name: string; widgetType: string; known: Set<string> } | null = null

async function findUnconfirmedTile(): Promise<WebviewWidget | undefined> {
  const sent = unconfirmedTile
  if (!sent) return undefined
  const { dashboards } = await apiRequest<{ dashboards: WebviewDashboard[] }>(
    `/api/v1/webview/sites/${props.siteId}/operator/dashboards`,
  )
  return dashboards
    .find((d) => d.id === sent.dashId)
    ?.widgets?.find((w) => !sent.known.has(w.id) && w.name === sent.name && w.widgetType === sent.widgetType)
}

async function saveWidget(payload: WidgetDraftPayload) {
  const dash = selectedDash.value
  if (!dash || savingWidget.value) return
  savingWidget.value = true
  try {
    // If an earlier try did add the tile, this save changes that one instead of adding a second.
    const existingId = payload.id || (await findUnconfirmedTile())?.id
    if (existingId) {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/widgets/${existingId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: payload.name,
          widgetType: payload.widgetType,
          registerMappingId: payload.registerMappingId || undefined,
          style: payload.style,
          extra: payload.extra,
        }),
      })
    } else {
      unconfirmedTile = {
        dashId: dash.id,
        name: payload.name,
        widgetType: payload.widgetType,
        known: new Set(renderedWidgets.value.map((w) => w.id)),
      }
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/dashboards/${dash.id}/widgets`, {
        method: 'POST',
        body: JSON.stringify({
          name: payload.name,
          widgetType: payload.widgetType,
          registerMappingId: payload.registerMappingId || undefined,
          sortOrder: renderedWidgets.value.length,
          style: payload.style,
          extra: payload.extra,
        }),
      }).catch(async (err: unknown) => {
        if (!mayHaveBeenSaved(err)) unconfirmedTile = null
        else if (await findUnconfirmedTile().catch(() => undefined)) return
        throw err
      })
    }
    toast.success(
      payload.id
        ? t('siteAdmin.webviewManage.dashboards.toasts.tileUpdated', { name: payload.name })
        : t('siteAdmin.webviewManage.dashboards.toasts.tileAdded', { name: payload.name }),
    )
    unconfirmedTile = null
    widgetModalOpen.value = false
    editingWidget.value = null
    void props.onReload?.()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileSaveFailed'))
  } finally {
    savingWidget.value = false
  }
}

async function resizeWidgetOnCanvas(w: WebviewWidget, nextSize: TileSize) {
  const dash = selectedDash.value
  if (!dash) return
  const nextStyle = { ...(w.style || {}), tileSize: nextSize }
  const nextWidgets = dash.widgets.map((item) =>
    item.id === w.id ? { ...item, style: nextStyle } : item,
  )
  props.onDashboardWidgetsUpdated?.(dash.id, nextWidgets)
  try {
    await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/widgets/${w.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ style: nextStyle }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileResizeFailed'))
    void props.onReload?.()
  }
}

async function reorderWidgetsOnCanvas(orderedWidgets: WebviewWidget[]) {
  const dash = selectedDash.value
  if (!dash) return
  const nextWidgets = orderedWidgets.map((w, idx) => ({ ...w, sortOrder: idx }))
  props.onDashboardWidgetsUpdated?.(dash.id, nextWidgets)
  try {
    await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/dashboards/${dash.id}/widgets/reorder`, {
      method: 'POST',
      body: JSON.stringify({ widgetIds: orderedWidgets.map((w) => w.id) }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileReorderFailed'))
    void props.onReload?.()
  }
}

function confirmDeleteWidget(w: WebviewWidget) {
  widgetModalOpen.value = false
  emit('request-delete', {
    title: t('siteAdmin.webviewManage.dashboards.deleteTileModal.title'),
    itemName: w.name,
    description: t('siteAdmin.webviewManage.dashboards.deleteTileModal.description'),
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/widgets/${w.id}`, { method: 'DELETE' })
        toast.success(t('siteAdmin.webviewManage.dashboards.toasts.tileRemoved', { name: w.name }))
        void props.onReload?.()
      } catch (err) {
        toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileRemoveFailed'))
      }
    },
  })
}
</script>

<template>
  <div class="space-y-4">
    <!-- Dashboard Selector Bar (Full-width strip, drag-to-reorder pages) -->
    <div class="wd-list">
      <div class="flex items-stretch gap-2 pr-4">
        <div
          v-active-tab
          class="wd-tabs min-w-0 flex-1 pr-5 pl-1 [mask-image:linear-gradient(to_left,transparent,black_1.25rem)]"
          role="tablist"
          :class="draggedDashId ? 'select-none' : ''"
        >
          <button
            v-for="d in orderedDashboards"
            :key="d.id"
            type="button"
            role="tab"
            :aria-selected="selectedDash?.id === d.id"
            draggable="true"
            :title="`${d.name} - ${t('siteAdmin.webviewManage.dashboards.dragTitle')}`"
            class="wd-tab h-auto min-h-11 self-stretch sm:min-h-10"
            :class="draggedDashId === d.id ? 'cursor-grabbing opacity-40' : 'cursor-grab'"
            @dragstart="onDashDragStart($event, d.id)"
            @dragover.prevent="onDashDragOver(d.id)"
            @drop.prevent="finishDashDrag"
            @dragend="finishDashDrag"
            @click="props.onSelectDashId?.(d.id)"
          >
            <GripVertical class="h-3.5 w-3.5 shrink-0 opacity-45" aria-hidden="true" />
            <Star v-if="d.isDefault" class="h-3 w-3 shrink-0 text-amber-400" :title="t('siteAdmin.webviewManage.dashboards.defaultTooltip')" />
            <span class="max-w-[160px] truncate sm:max-w-[220px]">{{ d.name }}</span>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ d.widgets.length }}
            </span>
          </button>

          <p v-if="dashboards.length === 0" class="px-3 py-3 text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.dashboards.emptyStrip') }}
          </p>
        </div>

        <button
          v-if="!isSubSite"
          type="button"
          :disabled="atLimit"
          class="my-2 inline-flex h-10 shrink-0 items-center gap-1.5 self-center rounded-lg bg-amber-500 px-3 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
          @click="openCreateDashboard"
        >
          <Plus class="h-3.5 w-3.5" aria-hidden="true" />
          <span class="max-sm:sr-only">{{ t('siteAdmin.webviewManage.dashboards.newButton') }}</span>
        </button>
      </div>

      <div v-if="selectedDash" class="wd-toolbar border-t border-b-0">
        <h2 class="min-w-0 truncate text-sm font-semibold text-white" :title="selectedDash.name">
          {{ selectedDash.name }}
        </h2>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-if="!isSubSite"
            type="button"
            :disabled="tilesFull"
            class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg bg-amber-500 px-3 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            @click="openCreateWidget"
          >
            <Plus class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.addTileButton') }}
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
            @click="openEditDashboard(selectedDash)"
          >
            <SlidersHorizontal class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.settingsButton') }}
          </button>
          <RouterLink
            :to="`/sites/${siteId}/webview/${selectedDash.id}`"
            class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 sm:h-9"
          >
            <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.liveViewButton') }}
          </RouterLink>
          <button
            type="button"
            :title="t('siteAdmin.webviewManage.dashboards.deleteAria')"
            :aria-label="t('siteAdmin.webviewManage.dashboards.deleteAria')"
            class="flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
            @click="confirmDeleteDashboard(selectedDash)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </div>

    <!-- Empty Dashboards State -->
    <div
      v-if="!selectedDash"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <LayoutGrid class="h-9 w-9 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">
        {{ isSubSite ? t('siteAdmin.webviewManage.dashboards.emptyTitleSubSite') : t('siteAdmin.webviewManage.dashboards.emptyTitle') }}
      </p>
      <p class="mt-1 max-w-md text-xs text-slate-400">
        {{ isSubSite ? t('siteAdmin.webviewManage.dashboards.emptyDescSubSite') : t('siteAdmin.webviewManage.dashboards.emptyDesc') }}
      </p>
      <button
        v-if="isSubSite"
        type="button"
        class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
        @click="emit('open-import', 'dashboards')"
      >
        <Download class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
      </button>
      <button
        v-else
        type="button"
        class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
        @click="openCreateDashboard"
      >
        <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.newButton') }}
      </button>
    </div>

    <!-- Selected Dashboard WYSIWYG Studio -->
    <div v-else class="space-y-4">
      <DashboardTileGrid
        :widgets="renderedWidgets"
        :site-id="siteId"
        :layout="selectedDash.layout"
        :mappings-by-id="mappingMap"
        :editing="!isSubSite"
        :full="tilesFull"
        :preview="isSubSite"
        @add="openCreateWidget"
        @edit="openEditWidget"
        @delete="confirmDeleteWidget"
        @resize="resizeWidgetOnCanvas"
        @reorder="reorderWidgetsOnCanvas"
      />
    </div>

    <DashboardOptionsModal
      :open="dashModalOpen"
      :dashboard="editingDash"
      :default-if-new="dashboards.length === 0"
      :default-only="isSubSite"
      @close="dashModalOpen = false"
      @save="saveDashboard"
    />

    <WidgetEditModal
      :open="widgetModalOpen"
      :widget="editingWidget"
      :saving="savingWidget"
      :devices="devices"
      :mappings="mappings"
      @close="widgetModalOpen = false"
      @save="saveWidget"
      @delete="confirmDeleteWidget"
    />
  </div>
</template>
