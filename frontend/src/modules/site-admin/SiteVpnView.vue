<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { CornerDownRight, Download, Pencil, RefreshCw, ShieldCheck, X } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { SiteVpnDetails, VpnPeer, VpnPeerConfigDownload, VpnPeerType } from '../../types/iam'
import { formatBytes, formatDurationSeconds } from '../../utils/format'
import { validateOptionalText, validateRequiredText } from '../../utils/validation'
import StatusBadge from '../../components/StatusBadge.vue'
import VpnConfigModal from '../../components/VpnConfigModal.vue'

const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))

const vpnDetails = ref<SiteVpnDetails | null>(null)
const loadingVpn = ref(false)
const activeFilter = ref<'ALL' | 'USER' | 'MANAGEMENT' | 'SITE'>('ALL')
const activeConfig = ref<VpnPeerConfigDownload | null>(null)

// Edit endpoint modal state
const editingPeer = ref<VpnPeer | null>(null)
const editName = ref('')
const editNotes = ref('')
const editSubmitted = ref(false)
const savingPeer = ref(false)

const editTitleId = `wd-op-edit-peer-${useId()}`
const editModalRef = ref<HTMLElement | null>(null)
const editNameInputRef = ref<HTMLInputElement | null>(null)
let previouslyFocused: HTMLElement | null = null

let pollTimer: number | null = null

const editNameErr = computed(() =>
  editSubmitted.value
    ? validateRequiredText(editName.value, t('siteAdmin.vpn.editModal.nameField'), { min: 2, max: 100 })
    : null,
)
const editNotesErr = computed(() =>
  editSubmitted.value
    ? validateOptionalText(editNotes.value, t('siteAdmin.vpn.editModal.notesField'), 500)
    : null,
)

const filteredPeers = computed(() => {
  const list = vpnDetails.value?.peers || []
  if (activeFilter.value === 'ALL') return list
  return list.filter((p) => p.peerType === activeFilter.value)
})

const filterTabs = computed(
  () =>
    [
      { id: 'ALL', label: t('siteAdmin.vpn.filters.all', { count: vpnDetails.value?.peers.length ?? 0 }) },
      { id: 'USER', label: t('siteAdmin.vpn.filters.user') },
      { id: 'MANAGEMENT', label: t('siteAdmin.vpn.filters.management') },
      { id: 'SITE', label: t('siteAdmin.vpn.filters.site') },
    ] as const,
)

function isMikrotikPeer(p: VpnPeer): boolean {
  return (p.peerType === 'SITE' || p.peerType === 'MANAGEMENT') && p.configFormat === 'MIKROTIK'
}

function downloadLabel(p: VpnPeer): string {
  return isMikrotikPeer(p) ? t('siteAdmin.vpn.downloadRsc') : t('siteAdmin.vpn.downloadConf')
}

function downloadTooltip(p: VpnPeer): string {
  if (isMikrotikPeer(p)) {
    if (p.parentPeerId) {
      return t('siteAdmin.vpn.tooltips.downloadSnippetRsc', { iface: p.wgInterfaceName || 'WireGuard' })
    }
    return t('siteAdmin.vpn.tooltips.downloadFullRsc')
  }
  return t('siteAdmin.vpn.tooltips.downloadWgConf')
}

async function loadOperatorVpn(silent = false) {
  if (!siteId.value || site.value?.vpnMode !== 'MANAGED') {
    vpnDetails.value = null
    return
  }
  if (!silent) loadingVpn.value = true
  try {
    vpnDetails.value = await apiRequest<SiteVpnDetails>(
      `/api/v1/iam/sites/${siteId.value}/operator/vpn/peers`,
    )
  } catch (err) {
    if (!silent) toast.error(err, t('siteAdmin.vpn.toasts.loadFailed'))
  } finally {
    loadingVpn.value = false
  }
}

async function downloadConfig(p: VpnPeer) {
  try {
    activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
      `/api/v1/iam/sites/${siteId.value}/operator/vpn/peers/${p.id}/config`,
    )
  } catch (err) {
    toast.error(err, t('siteAdmin.vpn.toasts.downloadFailed'))
  }
}

function openEditModal(p: VpnPeer) {
  editingPeer.value = p
  editName.value = p.name
  editNotes.value = p.notes || ''
  editSubmitted.value = false
}

function closeEditModal() {
  if (savingPeer.value) return
  editingPeer.value = null
}

watch(editingPeer, async (peer) => {
  if (peer) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    editNameInputRef.value?.focus()
  } else if (previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

function onKeydown(e: KeyboardEvent) {
  if (!editingPeer.value) return
  if (e.key === 'Escape') {
    closeEditModal()
    return
  }
  if (e.key === 'Tab' && editModalRef.value) {
    const focusables = Array.from(
      editModalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null)
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
}

async function savePeerEdit() {
  const peer = editingPeer.value
  if (!peer || savingPeer.value) return
  editSubmitted.value = true
  const nErr = validateRequiredText(editName.value, t('siteAdmin.vpn.editModal.nameField'), { min: 2, max: 100 })
  const noteErr = validateOptionalText(editNotes.value, t('siteAdmin.vpn.editModal.notesField'), 500)
  if (nErr || noteErr) {
    toast.error(nErr || noteErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingPeer.value = true
  try {
    const res = await apiRequest<{ peer: VpnPeer }>(
      `/api/v1/iam/sites/${siteId.value}/operator/vpn/peers/${peer.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: editName.value.trim(),
          notes: editNotes.value.trim(),
        }),
      },
    )
    editingPeer.value = null
    toast.success(t('siteAdmin.vpn.toasts.updated', { name: res.peer.name }))
    await loadOperatorVpn(true)
  } catch (err) {
    toast.error(err, t('siteAdmin.vpn.toasts.updateFailed'))
  } finally {
    savingPeer.value = false
  }
}

function peerBadge(peerType: VpnPeerType) {
  switch (peerType) {
    case 'USER':
      return { label: t('siteAdmin.vpn.peerTypes.USER'), cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30' }
    case 'MANAGEMENT':
      return {
        label: t('siteAdmin.vpn.peerTypes.MANAGEMENT'),
        cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
      }
    case 'SITE':
      return { label: t('siteAdmin.vpn.peerTypes.SITE'), cls: 'bg-violet-500/15 text-violet-300 border-violet-500/30' }
    default:
      return { label: peerType, cls: 'bg-slate-800 text-slate-300 border-slate-700' }
  }
}

onMounted(async () => {
  document.addEventListener('keydown', onKeydown)
  if (siteStore.sites.length === 0) {
    await siteStore.fetchSites()
  }
  await loadOperatorVpn(false)
  pollTimer = window.setInterval(() => {
    if (!document.hidden && site.value?.vpnMode === 'MANAGED') {
      void loadOperatorVpn(true)
    }
  }, 15000)
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

watch(siteId, async () => {
  await loadOperatorVpn(false)
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.vpn.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.vpn.subtitle') }}
        </p>
      </div>
      <button
        type="button"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 md:inline-flex sm:self-auto"
        @click="loadOperatorVpn(false)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingVpn }" aria-hidden="true" />
        {{ t('common.actions.refresh') }}
      </button>
    </div>

    <div
      v-if="site && site.vpnMode !== 'MANAGED'"
      role="status"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-6 text-center text-xs text-slate-400"
    >
      {{ t('siteAdmin.vpn.externalServerNotice') }}
    </div>

    <section v-else class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 px-4 py-3.5 sm:px-5">
        <div class="flex flex-wrap items-center gap-2">
          <ShieldCheck class="h-4 w-4 text-amber-400" aria-hidden="true" />
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.vpn.endpointsTitle') }}</h2>
          <StatusBadge v-if="vpnDetails" :status="(vpnDetails.server.status as any) || 'UNKNOWN'" size="sm" />
        </div>
        <p v-if="vpnDetails" class="hidden font-mono text-[11px] tabular-nums text-slate-400 md:block">
          {{ vpnDetails.server.publicHost }}:{{ vpnDetails.server.listenPort }} | {{ vpnDetails.server.subnetCidr }} |
          {{
            t('siteAdmin.vpn.onlineCount', {
              connected: vpnDetails.server.connectedPeers,
              total: vpnDetails.server.totalPeers,
            })
          }}
        </p>
      </div>

      <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto border-b border-slate-800/70 bg-slate-950/40 px-4 py-2.5 sm:px-5">
        <button
          v-for="tab in filterTabs"
          :key="tab.id"
          type="button"
          :aria-pressed="activeFilter === tab.id"
          class="inline-flex h-9 shrink-0 items-center rounded-lg border px-2.5 text-[11px] font-medium transition sm:h-7"
          :class="
            activeFilter === tab.id
              ? 'border-amber-500/50 bg-amber-500/15 text-amber-200'
              : 'border-slate-800 bg-slate-900 text-slate-400 hover:text-slate-200'
          "
          @click="activeFilter = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Loading Skeleton -->
      <div v-if="loadingVpn && !vpnDetails" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 3" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4 sm:px-5">
          <div class="space-y-2">
            <div class="h-4 w-40 rounded bg-slate-800" />
            <div class="h-3 w-28 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div
            v-for="p in filteredPeers"
            :key="p.id"
            class="space-y-2.5 p-4 text-xs"
            :class="{ 'bg-slate-950/35 pl-7': Boolean(p.parentPeerId) }"
          >
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" />
                  <span
                    class="inline-block h-2 w-2 shrink-0 rounded-full"
                    :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                    aria-hidden="true"
                  />
                  <span class="truncate text-sm font-semibold text-white">{{ p.name }}</span>
                </div>
                <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                  {{
                    t('siteAdmin.vpn.interfaceOnRouter', {
                      iface: p.wgInterfaceName || 'wg',
                      router: p.parentPeerName || t('siteAdmin.vpn.routerFallback'),
                    })
                  }}
                </p>
                <p v-if="p.notes" class="mt-0.5 break-words text-[11px] text-slate-400">{{ p.notes }}</p>
              </div>
              <span class="shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px]" :class="peerBadge(p.peerType).cls">
                {{ peerBadge(p.peerType).label }}
              </span>
            </div>

            <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 font-mono text-[11px] tabular-nums">
              <span class="text-slate-200">{{ p.assignedIp }}</span>
              <span v-if="!p.isEnabled" class="text-rose-400">{{ t('siteAdmin.vpn.statusDisabled') }}</span>
              <span v-else-if="p.connected" class="text-emerald-300">
                {{ t('siteAdmin.vpn.statusOnline', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
              </span>
              <span v-else class="text-slate-400">
                {{
                  p.handshakeAgeSeconds !== undefined
                    ? t('siteAdmin.vpn.statusAgo', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                    : t('siteAdmin.vpn.statusOffline')
                }}
              </span>
            </div>

            <div class="grid grid-cols-2 gap-2">
              <button
                type="button"
                class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
                @click="openEditModal(p)"
              >
                <Pencil class="h-3.5 w-3.5" aria-hidden="true" />
                {{ t('siteAdmin.vpn.editAction') }}
              </button>
              <button
                v-if="p.canDownloadConfig"
                type="button"
                :title="downloadTooltip(p)"
                class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 text-xs font-medium text-amber-200 transition hover:bg-amber-500/25"
                @click="downloadConfig(p)"
              >
                <Download class="h-3.5 w-3.5" aria-hidden="true" />
                {{ downloadLabel(p) }}
              </button>
            </div>
          </div>
          <div v-if="!loadingVpn && filteredPeers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.vpn.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('siteAdmin.vpn.table.endpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vpn.table.type') }}</th>
                <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vpn.table.vpnIp') }}</th>
                <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vpn.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('siteAdmin.vpn.table.rxTx') }}</th>
                <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('siteAdmin.vpn.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr
                v-for="p in filteredPeers"
                :key="p.id"
                class="hover:bg-slate-800/30"
                :class="{ 'bg-slate-950/35': Boolean(p.parentPeerId) }"
              >
                <td class="max-w-[260px] px-4 py-3 sm:px-5" :class="{ 'pl-8 sm:pl-10': Boolean(p.parentPeerId) }">
                  <div class="flex items-center gap-2">
                    <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" />
                    <span
                      class="inline-block h-2 w-2 shrink-0 rounded-full"
                      :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                      aria-hidden="true"
                    />
                    <span class="truncate font-medium text-white" :title="p.name">{{ p.name }}</span>
                  </div>
                  <p v-if="p.parentPeerId" class="mt-0.5 truncate text-[11px] text-slate-400">
                    {{
                      t('siteAdmin.vpn.extraInterfaceOnRouter', {
                        iface: p.wgInterfaceName || 'wg',
                        router: p.parentPeerName || t('siteAdmin.vpn.routerFallback'),
                      })
                    }}
                  </p>
                  <p v-if="p.notes" class="mt-0.5 truncate text-[11px] text-slate-500" :title="p.notes">{{ p.notes }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-3">
                  <span class="rounded border px-1.5 py-0.5 font-mono text-[10px]" :class="peerBadge(p.peerType).cls">
                    {{ peerBadge(p.peerType).label }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono tabular-nums text-slate-200">{{ p.assignedIp }}</td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-[11px] tabular-nums">
                  <span v-if="!p.isEnabled" class="text-rose-400">{{ t('siteAdmin.vpn.statusDisabled') }}</span>
                  <span v-else-if="p.connected" class="text-emerald-300">
                    {{ t('siteAdmin.vpn.statusOnline', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
                  </span>
                  <span v-else class="text-slate-400">
                    {{
                      p.handshakeAgeSeconds !== undefined
                        ? t('siteAdmin.vpn.statusAgo', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                        : t('siteAdmin.vpn.statusOffline')
                    }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-[11px] tabular-nums">
                  <span class="text-emerald-300">{{ formatBytes(p.rxBytes) }}</span>
                  <span class="mx-1 text-slate-600">/</span>
                  <span class="text-sky-300">{{ formatBytes(p.txBytes) }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right sm:px-5">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      :title="t('siteAdmin.vpn.editTooltip')"
                      :aria-label="t('siteAdmin.vpn.editAria', { name: p.name })"
                      class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-900 px-2 text-[11px] font-medium text-slate-200 transition hover:bg-slate-800"
                      @click="openEditModal(p)"
                    >
                      <Pencil class="h-3 w-3" aria-hidden="true" />
                      {{ t('siteAdmin.vpn.editAction') }}
                    </button>
                    <button
                      v-if="p.canDownloadConfig"
                      type="button"
                      :title="downloadTooltip(p)"
                      class="inline-flex h-7 items-center gap-1 rounded border border-amber-500/40 bg-amber-500/15 px-2.5 text-[11px] font-medium text-amber-200 transition hover:bg-amber-500/25"
                      @click="downloadConfig(p)"
                    >
                      <Download class="h-3 w-3" aria-hidden="true" />
                      {{ downloadLabel(p) }}
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="!loadingVpn && filteredPeers.length === 0">
                <td colspan="6" class="px-4 py-6 text-center text-slate-500">
                  {{ t('siteAdmin.vpn.empty') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </section>

    <VpnConfigModal :config="activeConfig" @close="activeConfig = null" />

    <!-- Edit Endpoint Modal (Name & Notes) -->
    <Teleport to="body">
      <div
        v-if="editingPeer"
        class="safe-top safe-bottom safe-x fixed inset-0 z-[60] flex items-center justify-center bg-black/75 backdrop-blur-xs"
        @click.self="closeEditModal"
      >
        <div class="w-full max-w-md px-4 py-4">
          <div
            ref="editModalRef"
            role="dialog"
            aria-modal="true"
            :aria-labelledby="editTitleId"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
              <div class="min-w-0">
                <h2 :id="editTitleId" class="truncate text-sm font-semibold text-white">
                  {{ t('siteAdmin.vpn.editModal.title') }}
                </h2>
                <p class="mt-0.5 truncate font-mono text-[11px] text-slate-400">
                  {{ editingPeer.assignedIp }} | {{ peerBadge(editingPeer.peerType).label }}
                  <template v-if="editingPeer.wgInterfaceName"> | {{ editingPeer.wgInterfaceName }}</template>
                </p>
              </div>
              <button
                type="button"
                :aria-label="t('siteAdmin.vpn.editModal.closeAria')"
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="closeEditModal"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="savePeerEdit">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
                <div>
                  <label for="op-edit-peer-name" class="mb-1 block text-xs text-slate-400">
                    {{ t('siteAdmin.vpn.editModal.nameLabel') }}
                  </label>
                  <input
                    id="op-edit-peer-name"
                    ref="editNameInputRef"
                    v-model="editName"
                    type="text"
                    maxlength="100"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                    :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  />
                  <p v-if="editNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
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
                    :class="editNotesErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  />
                  <p v-if="editNotesErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNotesErr }}</p>
                </div>
              </div>

              <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-end">
                <button
                  type="button"
                  :disabled="savingPeer"
                  class="inline-flex h-10 w-full items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9 sm:w-auto"
                  @click="closeEditModal"
                >
                  {{ t('common.actions.cancel') }}
                </button>
                <button
                  type="submit"
                  :disabled="savingPeer"
                  class="inline-flex h-10 w-full items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9 sm:w-auto"
                >
                  {{ savingPeer ? t('siteAdmin.vpn.editModal.saving') : t('common.actions.save') }}
                </button>
              </div>
            </form>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
