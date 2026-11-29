<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  Check,
  Copy,
  Download,
  Eye,
  EyeOff,
  KeyRound,
  Pencil,
  Plus,
  Power,
  RefreshCw,
  RotateCw,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import { apiRequest } from '../services/api'
import { useToastStore } from '../stores/toast'
import type {
  MikrotikConfigMode,
  MikrotikTemplateSummary,
  SiteVpnDetails,
  VpnPeer,
  VpnPeerConfigDownload,
  VpnPeerType,
} from '../types/iam'
import { formatBytes, formatDurationSeconds } from '../utils/format'
import StatusBadge from './StatusBadge.vue'
import CustomSelect, { type SelectOption } from './CustomSelect.vue'
import ConfirmActionModal from './ConfirmActionModal.vue'
import DeleteConfirmModal from './DeleteConfirmModal.vue'
import VpnConfigModal from './VpnConfigModal.vue'
import TablePagination from './TablePagination.vue'
import { usePagination } from '../composables/usePagination'

const props = defineProps<{
  siteId: string
}>()

const toast = useToastStore()

const details = ref<SiteVpnDetails | null>(null)
const templates = ref<MikrotikTemplateSummary[]>([])
const loading = ref(false)
const togglingServer = ref(false)
const restartingServer = ref(false)
const copiedKey = ref<string | null>(null)

// Unified endpoints list (system immutables + user + management + site)
type PeerFilter = 'ALL' | 'SYSTEM' | 'USER' | 'MANAGEMENT' | 'SITE'
const activeFilter = ref<PeerFilter>('ALL')
const searchQuery = ref('')

function normalizePeerType(t: VpnPeerType): VpnPeerType {
  if (t === 'ROUTER_4G') return 'MANAGEMENT'
  if (t === 'MIKROTIK') return 'SITE'
  return t
}

const allPeers = computed(() => details.value?.peers || [])

const filteredPeers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return allPeers.value.filter((p) => {
    const nt = normalizePeerType(p.peerType)
    if (activeFilter.value === 'SYSTEM' && !p.isSystem) return false
    if (activeFilter.value !== 'ALL' && activeFilter.value !== 'SYSTEM' && nt !== activeFilter.value) return false
    if (!q) return true
    return (
      p.name.toLowerCase().includes(q) ||
      p.assignedIp.toLowerCase().includes(q) ||
      (p.notes || '').toLowerCase().includes(q) ||
      (p.endpoint || '').toLowerCase().includes(q)
    )
  })
})
const peersPag = usePagination(filteredPeers)

// Download modal
const activeConfig = ref<VpnPeerConfigDownload | null>(null)

// Add / Edit Peer Modal
const showPeerModal = ref(false)
const editingPeer = ref<VpnPeer | null>(null)
const formType = ref<'USER' | 'MANAGEMENT' | 'SITE'>('USER')
const formName = ref('')
const formAssignedIp = ref('')
const formNotes = ref('')
const formMkMode = ref<MikrotikConfigMode>('FULL')
const formMkTemplate = ref('hap-lite')
const formAdminPass = ref('')
const showAdminPass = ref(false)
const savingPeer = ref(false)

const isMikrotikForm = computed(() => formType.value === 'SITE' || formType.value === 'MANAGEMENT')
const templateOptions = computed<SelectOption[]>(() =>
  templates.value.map((t) => ({
    value: t.key,
    label: `${t.name} (${t.deviceType})`,
    description: t.description,
  })),
)

// Confirm modals
const peerToDelete = ref<VpnPeer | null>(null)
const peerToRotate = ref<VpnPeer | null>(null)
const confirmToggleVpn = ref(false)
const rotating = ref(false)

let pollTimer: number | null = null

async function loadVPN(silent = false) {
  if (!props.siteId) return
  if (!silent) loading.value = true
  try {
    details.value = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn`)
  } catch (err) {
    if (!silent) toast.error(err, 'Failed to load managed VPN details')
  } finally {
    loading.value = false
  }
}

async function loadTemplates() {
  try {
    const res = await apiRequest<{ templates: MikrotikTemplateSummary[] }>('/api/v1/iam/admin/mikrotik-templates')
    templates.value = res.templates || []
    if (templates.value.length > 0 && !templates.value.some((t) => t.key === formMkTemplate.value)) {
      formMkTemplate.value = templates.value[0].key
    }
  } catch {
    // fallback silently
  }
}

onMounted(() => {
  void loadVPN(false)
  void loadTemplates()
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadVPN(true)
  }, 15000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

watch(
  () => props.siteId,
  () => {
    void loadVPN(false)
  },
)

async function copyText(val: string) {
  try {
    await navigator.clipboard.writeText(val)
    copiedKey.value = val
    window.setTimeout(() => {
      if (copiedKey.value === val) copiedKey.value = null
    }, 1500)
  } catch {
    // ignore
  }
}

function generatePassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%*+-_'
  const arr = new Uint32Array(18)
  crypto.getRandomValues(arr)
  formAdminPass.value = Array.from(arr, (n) => chars[n % chars.length]).join('')
  showAdminPass.value = true
}

function openCreatePeerModal() {
  editingPeer.value = null
  formType.value = 'USER'
  formName.value = ''
  formAssignedIp.value = ''
  formNotes.value = ''
  formMkMode.value = 'FULL'
  formMkTemplate.value = templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  showAdminPass.value = false
  showPeerModal.value = true
}

function openEditPeerModal(p: VpnPeer) {
  editingPeer.value = p
  const nt = normalizePeerType(p.peerType)
  formType.value = nt === 'MANAGEMENT' || nt === 'SITE' ? nt : 'USER'
  formName.value = p.name
  formAssignedIp.value = p.assignedIp
  formNotes.value = p.notes || ''
  formMkMode.value = p.mikrotikConfigMode || 'FULL'
  formMkTemplate.value = p.mikrotikTemplateKey || templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  showAdminPass.value = false
  showPeerModal.value = true
}

function isMikrotikPeer(p: VpnPeer): boolean {
  const nt = normalizePeerType(p.peerType)
  return nt === 'SITE' || nt === 'MANAGEMENT'
}

async function submitPeerForm() {
  if (!formName.value.trim() || formName.value.trim().length < 2) {
    toast.error('Endpoint name must be at least 2 characters.', 'Validation Error')
    return
  }
  savingPeer.value = true
  try {
    if (!editingPeer.value) {
      const payload: Record<string, unknown> = {
        name: formName.value.trim(),
        peerType: formType.value,
        notes: formNotes.value.trim(),
      }
      if (formAssignedIp.value.trim()) {
        payload.assignedIp = formAssignedIp.value.trim()
      }
      if (isMikrotikForm.value) {
        payload.mikrotikConfigMode = formMkMode.value
        if (formMkMode.value === 'FULL') {
          payload.mikrotikTemplateKey = formMkTemplate.value
          if (formAdminPass.value) {
            payload.adminPassword = formAdminPass.value
          }
        }
      }
      const res = await apiRequest<{
        peer: VpnPeer
        config?: VpnPeerConfigDownload
        warnings?: string[]
      }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers`, {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      showPeerModal.value = false
      toast.success(`Added ${res.peer.name} (${res.peer.assignedIp}).`)
      if (res.warnings?.length) {
        toast.warning(res.warnings.join(' '))
      }
      if (res.config) {
        activeConfig.value = res.config
      }
      await loadVPN(true)
    } else {
      const payload: Record<string, unknown> = {
        name: formName.value.trim(),
        notes: formNotes.value.trim(),
      }
      if (isMikrotikPeer(editingPeer.value)) {
        payload.mikrotikConfigMode = formMkMode.value
        if (formMkMode.value === 'FULL') {
          payload.mikrotikTemplateKey = formMkTemplate.value
          if (formAdminPass.value) {
            payload.adminPassword = formAdminPass.value
          }
        }
      }
      await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${editingPeer.value.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      })
      showPeerModal.value = false
      toast.success(`Updated ${formName.value.trim()}.`)
      await loadVPN(true)
    }
  } catch (err) {
    toast.error(err, 'Failed to save VPN endpoint')
  } finally {
    savingPeer.value = false
  }
}

async function togglePeerEnabled(p: VpnPeer) {
  try {
    const res = await apiRequest<{ peer: VpnPeer; warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${p.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({ isEnabled: !p.isEnabled }),
      },
    )
    toast.success(`${res.peer.name} ${res.peer.isEnabled ? 'enabled' : 'disabled'} live.`)
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    await loadVPN(true)
  } catch (err) {
    toast.error(err, 'Failed to update peer state')
  }
}

async function downloadPeerConfig(p: VpnPeer) {
  try {
    activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${p.id}/config`,
    )
  } catch (err) {
    toast.error(err, 'Failed to fetch endpoint config')
  }
}

async function confirmRotatePeer() {
  if (!peerToRotate.value || rotating.value) return
  const target = peerToRotate.value
  rotating.value = true
  try {
    const res = await apiRequest<{
      peer: VpnPeer
      config?: VpnPeerConfigDownload
      warnings?: string[]
    }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${target.id}/rotate-keys`, {
      method: 'POST',
    })
    peerToRotate.value = null
    toast.success(`Rotated WireGuard keys for ${target.name}.`)
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    if (res.config) {
      activeConfig.value = res.config
    }
    await loadVPN(true)
  } catch (err) {
    toast.error(err, 'Failed to rotate keys')
  } finally {
    rotating.value = false
  }
}

async function confirmDeletePeer() {
  const target = peerToDelete.value
  peerToDelete.value = null
  if (!target) return
  try {
    const res = await apiRequest<{ warnings?: string[] }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${target.id}`, {
      method: 'DELETE',
    })
    if (res?.warnings && res.warnings.length > 0) {
      toast.info(res.warnings[0])
    } else {
      toast.success(`Removed ${target.name} (${target.assignedIp}).`)
    }
    await loadVPN(true)
  } catch (err) {
    toast.error(err, 'Failed to delete endpoint')
  }
}

async function confirmToggleServerActive() {
  if (!details.value || togglingServer.value) return
  const nextActive = !details.value.server.isActive
  togglingServer.value = true
  try {
    details.value = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/active`, {
      method: 'POST',
      body: JSON.stringify({ active: nextActive }),
    })
    confirmToggleVpn.value = false
    toast.success(`Managed VPN server ${nextActive ? 'started' : 'stopped'}.`)
  } catch (err) {
    toast.error(err, 'Failed to toggle VPN server')
  } finally {
    togglingServer.value = false
  }
}

async function restartVpnServer() {
  if (restartingServer.value) return
  restartingServer.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/restart`, { method: 'POST' })
    toast.success('Managed VPN server restarted.')
    await loadVPN(true)
  } catch (err) {
    toast.error(err, 'Failed to restart VPN server')
  } finally {
    restartingServer.value = false
  }
}

function peerTypeBadge(t: VpnPeerType) {
  switch (normalizePeerType(t)) {
    case 'USER':
      return { label: 'User', cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30' }
    case 'MANAGEMENT':
      return { label: 'Management', cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30' }
    case 'SITE':
      return { label: 'Site', cls: 'bg-violet-500/15 text-violet-300 border-violet-500/30' }
    case 'SYSTEM_RELAY':
      return { label: 'System Relay', cls: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30' }
    case 'SYSTEM_ADMIN':
      return { label: 'Platform Admin', cls: 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30' }
    default:
      return { label: t, cls: 'bg-slate-800 text-slate-300 border-slate-700' }
  }
}
</script>

<template>
  <div class="space-y-5">
    <div v-if="loading && !details" class="rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center text-xs text-slate-400">
      Loading managed VPN server...
    </div>

    <template v-else-if="details">
      <!-- Managed VPN Server Header Card -->
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <ShieldCheck class="h-4 w-4 text-indigo-400" />
              <h2 class="text-sm font-semibold text-white">Managed WireGuard VPN Server</h2>
              <StatusBadge :status="(details.server.status as any) || 'UNKNOWN'" size="sm" />
              <span class="rounded border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300">
                {{ details.server.nodeName }}
              </span>
            </div>
            <p class="mt-1 hidden text-xs text-slate-400 md:block">
              Independent of WebView/VNC runner pause. Stopping this server disconnects all VPN clients and routers.
            </p>
          </div>
          <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
            <button
              type="button"
              class="hidden h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:inline-flex"
              @click="loadVPN(false)"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
              Refresh
            </button>
            <button
              type="button"
              :disabled="restartingServer || !details.server.isActive"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-8"
              @click="restartVpnServer"
            >
              <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': restartingServer }" />
              Restart
            </button>
            <button
              type="button"
              :disabled="togglingServer"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition disabled:opacity-50 sm:h-8"
              :class="
                details.server.isActive
                  ? 'border-rose-500/40 bg-rose-500/15 text-rose-200 hover:bg-rose-500/25'
                  : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
              "
              @click="confirmToggleVpn = true"
            >
              <Power class="h-3.5 w-3.5" />
              {{ details.server.isActive ? 'Stop VPN' : 'Start VPN' }}
            </button>
          </div>
        </div>

        <dl class="mt-4 grid grid-cols-2 gap-2.5 text-xs sm:gap-4 lg:grid-cols-4">
          <div class="min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3">
            <dt class="text-[11px] text-slate-500 sm:text-xs">Public Endpoint</dt>
            <dd class="mt-1 truncate font-mono text-[11px] text-slate-100 sm:break-all sm:whitespace-normal sm:text-xs">
              {{ details.server.publicHost }}:{{ details.server.listenPort }}
            </dd>
          </div>
          <div class="hidden min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3 md:block">
            <dt class="text-slate-500">VPN Subnet / Server IP</dt>
            <dd class="mt-1 font-mono text-slate-100">
              {{ details.server.subnetCidr }} <span class="text-slate-500">({{ details.server.serverIp }})</span>
            </dd>
          </div>
          <div class="min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3">
            <dt class="text-[11px] text-slate-500 sm:text-xs">Online Peers</dt>
            <dd class="mt-1 font-mono text-[11px] tabular-nums text-slate-100 sm:text-xs">
              {{ details.server.connectedPeers }} / {{ details.server.totalPeers }} online
              <span class="hidden text-[11px] text-slate-400 md:block">
                RX {{ formatBytes(details.server.rxBytes) }} | TX {{ formatBytes(details.server.txBytes) }}
              </span>
            </dd>
          </div>
          <div class="hidden min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3 md:block">
            <dt class="text-slate-500">Server Public Key (MTU {{ details.server.mtu }})</dt>
            <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
              <span class="truncate" :title="details.server.publicKey">{{ details.server.publicKey }}</span>
              <button
                type="button"
                class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-slate-400 hover:bg-slate-800 hover:text-white"
                @click="copyText(details.server.publicKey)"
              >
                <Check v-if="copiedKey === details.server.publicKey" class="h-3.5 w-3.5 text-emerald-400" />
                <Copy v-else class="h-3.5 w-3.5" />
              </button>
            </dd>
          </div>
        </dl>

        <p
          v-if="details.server.lastError"
          class="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
        >
          {{ details.server.lastError }}
        </p>
      </section>

      <!-- Unified Endpoints Table (System Immutables + Users + Management + Site) -->
      <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div class="flex flex-col gap-3 border-b border-slate-800 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between sm:px-5">
          <div>
            <h3 class="text-sm font-semibold text-white">VPN Endpoints</h3>
            <p class="mt-0.5 hidden text-[11px] text-slate-400 sm:block">
              Changes apply live to the WireGuard server with zero downtime.
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:w-auto"
            @click="openCreatePeerModal"
          >
            <Plus class="h-4 w-4" />
            Add Endpoint
          </button>
        </div>

        <!-- Filters & Search -->
        <div class="flex flex-col gap-2.5 border-b border-slate-800/70 bg-slate-950/40 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5">
          <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto">
            <button
              v-for="tab in ([
                { id: 'ALL', label: `All (${allPeers.length})` },
                { id: 'SYSTEM', label: 'System' },
                { id: 'USER', label: 'User' },
                { id: 'MANAGEMENT', label: 'Management' },
                { id: 'SITE', label: 'Site' },
              ] as const)"
              :key="tab.id"
              type="button"
              class="shrink-0 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition"
              :class="
                activeFilter === tab.id
                  ? 'border-indigo-500/50 bg-indigo-500/20 text-indigo-200'
                  : 'border-slate-800 bg-slate-900 text-slate-400 hover:text-slate-200'
              "
              @click="activeFilter = tab.id"
            >
              {{ tab.label }}
            </button>
          </div>
          <div class="relative w-full sm:w-64">
            <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              v-model="searchQuery"
              placeholder="Filter by name, IP, or note..."
              class="h-8 w-full rounded-lg border border-slate-800 bg-slate-950 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none"
            />
          </div>
        </div>

        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="p in peersPag.paginatedItems.value" :key="p.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span
                    class="inline-block h-2 w-2 shrink-0 rounded-full"
                    :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                  />
                  <span class="truncate text-sm font-semibold text-white" :class="{ 'line-through opacity-60': !p.isEnabled }">
                    {{ p.name }}
                  </span>
                </div>
                <p v-if="p.notes" class="mt-0.5 break-words text-[11px] text-slate-400">{{ p.notes }}</p>
              </div>
              <span
                class="shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px]"
                :class="peerTypeBadge(p.peerType).cls"
              >
                {{ peerTypeBadge(p.peerType).label }}
              </span>
            </div>

            <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 font-mono text-[11px]">
              <span class="text-slate-200">{{ p.assignedIp }}</span>
              <span v-if="!p.isEnabled" class="text-rose-400">Disabled</span>
              <span v-else-if="p.connected" class="text-emerald-300">
                Online ({{ formatDurationSeconds(p.handshakeAgeSeconds || 0) }})
              </span>
              <span v-else class="text-slate-400">
                {{ p.handshakeAgeSeconds !== undefined ? `${formatDurationSeconds(p.handshakeAgeSeconds)} ago` : 'Offline' }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 pt-0.5">
              <button
                v-if="p.canDownloadConfig"
                type="button"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-2.5 text-[11px] font-medium text-indigo-200 hover:bg-indigo-500/25"
                :title="isMikrotikPeer(p) ? 'Download MikroTik .rsc' : 'Download WireGuard .conf'"
                @click="downloadPeerConfig(p)"
              >
                <Download class="h-3.5 w-3.5" />
                {{ isMikrotikPeer(p) ? '.rsc' : '.conf' }}
              </button>
              <button
                v-if="!p.isSystem"
                type="button"
                class="inline-flex h-8 items-center rounded-lg border px-2.5 text-[11px] font-medium transition"
                :class="
                  p.isEnabled
                    ? 'border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700'
                    : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                "
                @click="togglePeerEnabled(p)"
              >
                {{ p.isEnabled ? 'Disable' : 'Enable' }}
              </button>
              <div class="ml-auto flex items-center gap-1.5">
                <button
                  v-if="!p.isSystem"
                  type="button"
                  title="Edit endpoint"
                  aria-label="Edit endpoint"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-white"
                  @click="openEditPeerModal(p)"
                >
                  <Pencil class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  title="Rotate WireGuard keys"
                  aria-label="Rotate WireGuard keys"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-amber-300"
                  @click="peerToRotate = p"
                >
                  <KeyRound class="h-3.5 w-3.5" />
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  title="Delete endpoint"
                  aria-label="Delete endpoint"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                  @click="peerToDelete = p"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </div>
          <div v-if="filteredPeers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            No VPN endpoints match this filter.
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-2.5 sm:px-5">Endpoint</th>
                <th class="px-4 py-2.5">Type</th>
                <th class="px-4 py-2.5">VPN IP</th>
                <th class="px-4 py-2.5">Live Status</th>
                <th class="px-4 py-2.5 text-right">RX / TX</th>
                <th class="px-4 py-2.5 text-right sm:px-5">Actions</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="p in peersPag.paginatedItems.value" :key="p.id" class="hover:bg-slate-800/30">
                <td class="px-4 py-3 sm:px-5">
                  <div class="flex items-center gap-2">
                    <span
                      class="inline-block h-2 w-2 shrink-0 rounded-full"
                      :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                    />
                    <span class="font-medium text-white" :class="{ 'line-through opacity-60': !p.isEnabled }">
                      {{ p.name }}
                    </span>
                    <span
                      v-if="p.isSystem"
                      class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[9px] uppercase text-slate-400"
                    >
                      System
                    </span>
                  </div>
                  <p v-if="p.notes" class="mt-0.5 text-[11px] text-slate-500">{{ p.notes }}</p>
                </td>
                <td class="px-4 py-3">
                  <div class="flex flex-wrap items-center gap-1">
                    <span
                      class="rounded border px-1.5 py-0.5 font-mono text-[10px]"
                      :class="peerTypeBadge(p.peerType).cls"
                    >
                      {{ peerTypeBadge(p.peerType).label }}
                    </span>
                    <span
                      v-if="isMikrotikPeer(p) && p.mikrotikConfigMode"
                      class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                    >
                      {{ p.mikrotikConfigMode === 'WIREGUARD_ONLY' ? 'WG Only' : p.mikrotikTemplateKey || 'Full' }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">{{ p.assignedIp }}</td>
                <td class="px-4 py-3 font-mono text-[11px]">
                  <span v-if="!p.isEnabled" class="text-rose-400">Disabled</span>
                  <span v-else-if="p.connected" class="text-emerald-300">
                    Online ({{ formatDurationSeconds(p.handshakeAgeSeconds || 0) }})
                  </span>
                  <span v-else class="text-slate-400">
                    {{ p.handshakeAgeSeconds !== undefined ? `${formatDurationSeconds(p.handshakeAgeSeconds)} ago` : 'Never connected' }}
                  </span>
                  <p v-if="p.endpoint" class="text-[10px] text-slate-500">{{ p.endpoint }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-[11px] tabular-nums text-slate-300">
                  <p class="text-emerald-300">{{ formatBytes(p.rxBytes) }}</p>
                  <p class="text-sky-300">{{ formatBytes(p.txBytes) }}</p>
                </td>
                <td class="px-4 py-3 text-right sm:px-5">
                  <div class="inline-flex flex-wrap items-center justify-end gap-1">
                    <button
                      v-if="p.canDownloadConfig"
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded border border-indigo-500/40 bg-indigo-500/15 px-2 text-[11px] font-medium text-indigo-200 hover:bg-indigo-500/25"
                      :title="isMikrotikPeer(p) ? 'Download MikroTik .rsc' : 'Download WireGuard .conf'"
                      @click="downloadPeerConfig(p)"
                    >
                      <Download class="h-3 w-3" />
                      {{ isMikrotikPeer(p) ? '.rsc' : '.conf' }}
                    </button>
                    <button
                      v-if="!p.isSystem"
                      type="button"
                      class="inline-flex h-7 items-center rounded border px-2 text-[11px] font-medium transition"
                      :class="
                        p.isEnabled
                          ? 'border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700'
                          : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                      "
                      @click="togglePeerEnabled(p)"
                    >
                      {{ p.isEnabled ? 'Disable' : 'Enable' }}
                    </button>
                    <button
                      v-if="!p.isSystem"
                      type="button"
                      title="Edit endpoint"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-white"
                      @click="openEditPeerModal(p)"
                    >
                      <Pencil class="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      title="Rotate WireGuard keys"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-amber-300"
                      @click="peerToRotate = p"
                    >
                      <KeyRound class="h-3 w-3" />
                    </button>
                    <button
                      v-if="!p.isSystem"
                      type="button"
                      title="Delete endpoint"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                      @click="peerToDelete = p"
                    >
                      <Trash2 class="h-3 w-3" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="filteredPeers.length === 0">
                <td colspan="6" class="px-4 py-8 text-center text-slate-500">
                  No VPN endpoints match this filter.
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="peersPag.page.value"
          v-model:page-size="peersPag.pageSize.value"
          :total-items="peersPag.totalItems.value"
        />
      </section>
    </template>

    <!-- Add / Edit Endpoint Modal -->
    <Teleport to="body">
      <div
        v-if="showPeerModal"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
        @click.self="showPeerModal = false"
      >
        <div class="max-h-[90dvh] w-full max-w-lg overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-base font-semibold text-white">
              {{ editingPeer ? `Edit ${editingPeer.name}` : 'Add VPN Endpoint' }}
            </h2>
            <button
              type="button"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showPeerModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <form class="mt-4 space-y-4" @submit.prevent="submitPeerForm">
            <div v-if="!editingPeer">
              <label class="mb-1.5 block text-xs text-slate-400">Endpoint Type</label>
              <div class="grid grid-cols-3 gap-2">
                <button
                  v-for="opt in ([
                    { value: 'USER', label: 'User' },
                    { value: 'MANAGEMENT', label: 'Management' },
                    { value: 'SITE', label: 'Site' },
                  ] as const)"
                  :key="opt.value"
                  type="button"
                  class="rounded-lg border px-3 py-2 text-center text-xs font-semibold transition"
                  :class="
                    formType === opt.value
                      ? 'border-indigo-500 bg-indigo-500/15 text-white'
                      : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                  "
                  @click="formType = opt.value"
                >
                  {{ opt.label }}
                </button>
              </div>
            </div>

            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">Endpoint Name</label>
                <input
                  v-model="formName"
                  placeholder="e.g. Operator Laptop / Pump #1"
                  class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">
                  VPN IP {{ editingPeer ? '(fixed)' : '(optional - auto)' }}
                </label>
                <input
                  v-model="formAssignedIp"
                  :disabled="Boolean(editingPeer)"
                  placeholder="Auto-assign"
                  class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-indigo-500 focus:outline-none disabled:opacity-60"
                />
              </div>
            </div>

            <!-- MikroTik 2-Mode Settings (applies to both MIKROTIK and ROUTER_4G) -->
            <div v-if="isMikrotikForm" class="space-y-3 rounded-xl border border-violet-500/25 bg-violet-950/15 p-3.5">
              <div>
                <label class="mb-1.5 block text-xs font-medium text-violet-200">MikroTik Configuration Mode</label>
                <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <button
                    type="button"
                    class="rounded-lg border px-3 py-2 text-left transition"
                    :class="
                      formMkMode === 'FULL'
                        ? 'border-violet-400 bg-violet-500/20 text-white'
                        : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                    "
                    @click="formMkMode = 'FULL'"
                  >
                    <p class="text-xs font-semibold">Full Configuration</p>
                    <p class="text-[10px] text-slate-400">Base template + admin pass + WG</p>
                  </button>
                  <button
                    type="button"
                    class="rounded-lg border px-3 py-2 text-left transition"
                    :class="
                      formMkMode === 'WIREGUARD_ONLY'
                        ? 'border-violet-400 bg-violet-500/20 text-white'
                        : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                    "
                    @click="formMkMode = 'WIREGUARD_ONLY'"
                  >
                    <p class="text-xs font-semibold">WireGuard Only</p>
                    <p class="text-[10px] text-slate-400">WG interface block only</p>
                  </button>
                </div>
              </div>

              <template v-if="formMkMode === 'FULL'">
                <div>
                  <label class="mb-1 block text-xs text-slate-300">Device Base Template</label>
                  <CustomSelect
                    v-model="formMkTemplate"
                    :options="templateOptions"
                    placeholder="Select device template"
                    aria-label="Device Base Template"
                  />
                </div>
                <div>
                  <div class="mb-1 flex items-center justify-between">
                    <label class="text-xs text-slate-300">
                      RouterOS Admin Password {{ editingPeer ? '(leave blank to keep existing)' : '' }}
                    </label>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 text-[11px] font-medium text-violet-300 hover:text-violet-200"
                      @click="generatePassword"
                    >
                      <Sparkles class="h-3 w-3" /> Generate Strong
                    </button>
                  </div>
                  <div class="relative">
                    <input
                      v-model="formAdminPass"
                      :type="showAdminPass ? 'text' : 'password'"
                      placeholder="Set admin password"
                      class="w-full rounded-lg border border-slate-700 bg-slate-950 py-2 pr-9 pl-3 font-mono text-xs text-white focus:border-violet-400 focus:outline-none"
                    />
                    <button
                      type="button"
                      class="absolute top-1/2 right-2.5 -translate-y-1/2 text-slate-400 hover:text-white"
                      @click="showAdminPass = !showAdminPass"
                    >
                      <EyeOff v-if="showAdminPass" class="h-4 w-4" />
                      <Eye v-else class="h-4 w-4" />
                    </button>
                  </div>
                </div>
              </template>
            </div>

            <div>
              <label class="mb-1 block text-xs text-slate-400">Notes (optional)</label>
              <input
                v-model="formNotes"
                placeholder="Location, router serial, or operator note"
                class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>

            <div class="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                class="inline-flex h-9 items-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 hover:bg-slate-800"
                @click="showPeerModal = false"
              >
                Cancel
              </button>
              <button
                type="submit"
                :disabled="savingPeer"
                class="inline-flex h-9 items-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white hover:bg-indigo-400 disabled:opacity-50"
              >
                {{ savingPeer ? 'Applying Live...' : editingPeer ? 'Save Changes' : 'Create Endpoint' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>

    <!-- Config Download / Copy Modal -->
    <VpnConfigModal :config="activeConfig" @close="activeConfig = null" />

    <!-- Confirm Start/Stop Managed VPN Server -->
    <ConfirmActionModal
      :open="confirmToggleVpn"
      :title="details?.server.isActive ? 'Stop Managed VPN Server' : 'Start Managed VPN Server'"
      :item-name="details ? `${details.server.publicHost}:${details.server.listenPort}` : ''"
      :description="
        details?.server.isActive
          ? 'Stopping the managed VPN server will immediately disconnect all users, management and site routers, and the site runner.'
          : 'Starting the managed VPN server will restore WireGuard connectivity for all enabled endpoints on this site.'
      "
      :confirm-label="details?.server.isActive ? 'Stop VPN Server' : 'Start VPN Server'"
      :tone="details?.server.isActive ? 'danger' : 'success'"
      :busy="togglingServer"
      @close="confirmToggleVpn = false"
      @confirm="confirmToggleServerActive"
    />

    <!-- Confirm Key Rotation -->
    <ConfirmActionModal
      :open="Boolean(peerToRotate)"
      title="Rotate WireGuard Keys"
      :item-name="peerToRotate ? `${peerToRotate.name} (${peerToRotate.assignedIp})` : ''"
      description="Generating new keys immediately replaces the peer public key on the live WireGuard server. The device or user must import the newly downloaded config to reconnect."
      confirm-label="Rotate Keys"
      tone="warning"
      :busy="rotating"
      @close="peerToRotate = null"
      @confirm="confirmRotatePeer"
    />

    <!-- Confirm Delete Endpoint -->
    <DeleteConfirmModal
      :open="Boolean(peerToDelete)"
      title="Delete VPN Endpoint"
      :item-name="peerToDelete ? `${peerToDelete.name} (${peerToDelete.assignedIp})` : ''"
      description="This peer will be immediately removed from the live WireGuard server and its IP will return to the site pool."
      @close="peerToDelete = null"
      @confirm="confirmDeletePeer"
    />
  </div>
</template>
