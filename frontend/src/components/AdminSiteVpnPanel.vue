<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Check,
  Copy,
  CornerDownRight,
  Download,
  Eye,
  EyeOff,
  KeyRound,
  Pencil,
  Plus,
  Power,
  RefreshCw,
  RotateCw,
  Router,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next'
import { apiRequest } from '../services/api'
import { useToastStore } from '../stores/toast'
import { copyToClipboard } from '../utils/clipboard'
import type {
  MikrotikSettings,
  MikrotikTemplateSummary,
  SiteLimits,
  SiteVpnDetails,
  VpnPeer,
  VpnPeerConfigDownload,
  VpnConfigFormat,
  VpnPeerType,
} from '../types/iam'
import { formatBytes, formatDurationSeconds } from '../utils/format'
import StatusBadge from './StatusBadge.vue'
import CustomSelect, { type SelectOption } from './CustomSelect.vue'
import ConfirmActionModal from './ConfirmActionModal.vue'
import DeleteConfirmModal from './DeleteConfirmModal.vue'
import VpnConfigModal from './VpnConfigModal.vue'
import RouterInfoModal from './RouterInfoModal.vue'
import TablePagination from './TablePagination.vue'
import { usePagination } from '../composables/usePagination'

const props = defineProps<{
  siteId: string
  siteLimits?: SiteLimits
}>()

const { t } = useI18n()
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

const allPeers = computed(() => details.value?.peers || [])

const filteredPeers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return allPeers.value.filter((p) => {
    const nt = p.peerType
    if (activeFilter.value === 'SYSTEM' && !p.isSystem) return false
    if (activeFilter.value !== 'ALL' && activeFilter.value !== 'SYSTEM' && nt !== activeFilter.value) return false
    if (!q) return true
    return (
      p.name.toLowerCase().includes(q) ||
      p.assignedIp.toLowerCase().includes(q) ||
      (p.notes || '').toLowerCase().includes(q) ||
      (p.endpoint || '').toLowerCase().includes(q) ||
      (p.wgInterfaceName || '').toLowerCase().includes(q) ||
      (p.parentPeerName || '').toLowerCase().includes(q)
    )
  })
})
const peersPag = usePagination(filteredPeers)

// Download modal
const activeConfig = ref<VpnPeerConfigDownload | null>(null)

const maxExtraWgInterfaces = computed(() =>
  props.siteLimits?.maxChildPeersPerRouter !== undefined ? Math.min(5, props.siteLimits.maxChildPeersPerRouter) : 3,
)
const physicalRouterCount = computed(
  () => allPeers.value.filter((p) => !p.isSystem && p.peerType === 'SITE' && !p.parentPeerId).length,
)
const managementRouterCount = computed(
  () => allPeers.value.filter((p) => !p.isSystem && p.peerType === 'MANAGEMENT' && !p.parentPeerId).length,
)
const effectiveMaxSiteRouters = computed(() =>
  props.siteLimits?.maxRouters !== undefined ? Math.min(500, props.siteLimits.maxRouters) : 500,
)
const effectiveMaxMgmtRouters = computed(() =>
  props.siteLimits?.maxRouters !== undefined ? Math.min(250, props.siteLimits.maxRouters) : 250,
)
const effectiveMaxVpnUsers = computed(() =>
  props.siteLimits?.maxVpnUsers !== undefined ? Math.min(200, props.siteLimits.maxVpnUsers) : 200,
)
const vpnUserCount = computed(
  () => allPeers.value.filter((p) => !p.isSystem && p.peerType === 'USER').length,
)

interface ExtraInterfaceDraft {
  key: string
  peerId?: string
  wgIndex?: number
  wgLabel: string
  name: string
  assignedIp: string
  notes: string
  origName?: string
  origNotes?: string
  markedForDelete?: boolean
}

let draftSeq = 0

// Add / Edit Peer Modal
const showPeerModal = ref(false)
const editingPeer = ref<VpnPeer | null>(null)
const formType = ref<'USER' | 'MANAGEMENT' | 'SITE'>('USER')
const formName = ref('')
const formAssignedIp = ref('')
const formNotes = ref('')
const formConfigFormat = ref<VpnConfigFormat>('MIKROTIK')
const formDeviceTemplate = ref('hap-lite')
const formAdminPass = ref('')
const DEFAULT_WAN_DNS = '1.1.1.1, 8.8.8.8'
const formLanSubnet = ref('')
const formWanMode = ref<'DHCP' | 'STATIC'>('DHCP')
const formWanAddress = ref('')
const formWanGateway = ref('')
const formWanDns = ref(DEFAULT_WAN_DNS)
const extraInterfaceDrafts = ref<ExtraInterfaceDraft[]>([])
const showAdminPass = ref(false)
const savingPeer = ref(false)

const isRouterTypeForm = computed(() => formType.value === 'SITE' || formType.value === 'MANAGEMENT')
const editingChildInterface = computed(() => Boolean(editingPeer.value?.parentPeerId))
const activeExtraDrafts = computed(() => extraInterfaceDrafts.value.filter((d) => !d.markedForDelete))
const plannedExtraInterfacesCount = computed(() => activeExtraDrafts.value.length)
const remainingExistingChildCount = computed(() =>
  extraInterfaceDrafts.value.filter((d) => Boolean(d.peerId) && !d.markedForDelete).length,
)
const selectedTemplate = computed(() => templates.value.find((t) => t.key === formDeviceTemplate.value) ?? null)
const templatesLoading = ref(false)
const templatesLoadFailed = ref(false)

function loadDeviceSettings(s?: MikrotikSettings) {
  formLanSubnet.value = s?.lanSubnet || ''
  formWanMode.value = s?.wanMode === 'STATIC' ? 'STATIC' : 'DHCP'
  formWanAddress.value = s?.wanAddress || ''
  formWanGateway.value = s?.wanGateway || ''
  formWanDns.value = s?.wanDns?.length ? s.wanDns.join(', ') : DEFAULT_WAN_DNS
}

// Only the groups the selected device type supports are sent; the server validates them.
// Requires a loaded template so an empty/in-flight template list can never drop static WAN fields.
function buildDeviceSettings(tpl: MikrotikTemplateSummary): MikrotikSettings {
  const s: MikrotikSettings = {}
  if (formLanSubnet.value.trim()) s.lanSubnet = formLanSubnet.value.trim()
  if (tpl.wanInterface && formWanMode.value === 'STATIC') {
    s.wanMode = 'STATIC'
    s.wanAddress = formWanAddress.value.trim()
    s.wanGateway = formWanGateway.value.trim()
    s.wanDns = formWanDns.value.split(/[\s,]+/).filter(Boolean)
  }
  return s
}

const templateOptions = computed<SelectOption[]>(() =>
  templates.value.map((t) => ({
    value: t.key,
    label: t.name,
  })),
)

// Confirm modals
const peerToDelete = ref<VpnPeer | null>(null)
const peerToRotate = ref<VpnPeer | null>(null)
const routerPeer = ref<VpnPeer | null>(null)
const confirmToggleVpn = ref(false)
const rotating = ref(false)

let pollTimer: number | null = null

async function loadVPN(silent = false) {
  if (!props.siteId) return
  if (!silent) loading.value = true
  try {
    details.value = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn`)
  } catch (err) {
    if (!silent) toast.error(err, t('platformAdmin.vpnPanel.toast.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadTemplates(notifyError = false) {
  templatesLoading.value = true
  try {
    const res = await apiRequest<{ templates: MikrotikTemplateSummary[] }>('/api/v1/iam/admin/mikrotik-templates')
    templates.value = res.templates || []
    templatesLoadFailed.value = false
    if (templates.value.length > 0 && !templates.value.some((tpl) => tpl.key === formDeviceTemplate.value)) {
      formDeviceTemplate.value = templates.value[0].key
    }
  } catch (err) {
    templatesLoadFailed.value = true
    if (notifyError) {
      toast.error(err, t('platformAdmin.vpnPanel.toast.loadTemplatesFailed'))
    }
  } finally {
    templatesLoading.value = false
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
  if (!(await copyToClipboard(val))) {
    toast.error(t('platformAdmin.vpnPanel.toast.copyFailed'))
    return
  }
  copiedKey.value = val
  window.setTimeout(() => {
    if (copiedKey.value === val) copiedKey.value = null
  }, 1500)
}

function generatePassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%*+-_'
  const arr = new Uint32Array(18)
  crypto.getRandomValues(arr)
  formAdminPass.value = Array.from(arr, (n) => chars[n % chars.length]).join('')
  showAdminPass.value = true
}

function recomputeNewDraftLabels() {
  let maxExisting = editingPeer.value?.wgInterfaceIndex || 1
  for (const d of extraInterfaceDrafts.value) {
    if (d.peerId && !d.markedForDelete && (d.wgIndex || 0) > maxExisting) {
      maxExisting = d.wgIndex || maxExisting
    }
  }
  let nextIdx = maxExisting + 1
  for (const d of extraInterfaceDrafts.value) {
    if (!d.peerId) {
      d.wgIndex = nextIdx
      d.wgLabel = `wg${nextIdx}`
      nextIdx++
    }
  }
}

function addExtraInterfaceDraft() {
  if (plannedExtraInterfacesCount.value >= maxExtraWgInterfaces.value) return
  draftSeq += 1
  extraInterfaceDrafts.value.push({
    key: `new-${draftSeq}`,
    wgLabel: 'wg',
    name: '',
    assignedIp: '',
    notes: '',
  })
  recomputeNewDraftLabels()
}

function removeExtraInterfaceDraft(draft: ExtraInterfaceDraft) {
  if (draft.peerId) {
    draft.markedForDelete = !draft.markedForDelete
    recomputeNewDraftLabels()
    return
  }
  extraInterfaceDrafts.value = extraInterfaceDrafts.value.filter((d) => d.key !== draft.key)
  recomputeNewDraftLabels()
}

function openCreatePeerModal() {
  editingPeer.value = null
  formType.value = 'USER'
  formName.value = ''
  formAssignedIp.value = ''
  formNotes.value = ''
  formConfigFormat.value = 'MIKROTIK'
  formDeviceTemplate.value = templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  loadDeviceSettings()
  extraInterfaceDrafts.value = []
  showAdminPass.value = false
  showPeerModal.value = true
  if (templates.value.length === 0 && !templatesLoading.value) {
    void loadTemplates(true)
  }
}

function openEditPeerModal(p: VpnPeer) {
  editingPeer.value = p
  const nt = p.peerType
  formType.value = nt === 'MANAGEMENT' || nt === 'SITE' ? nt : 'USER'
  formName.value = p.name
  formAssignedIp.value = p.assignedIp
  formNotes.value = p.notes || ''
  formConfigFormat.value = p.configFormat
  formDeviceTemplate.value = p.deviceTemplateKey || templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  loadDeviceSettings(p.deviceSettings)
  extraInterfaceDrafts.value = allPeers.value
    .filter((ch) => ch.parentPeerId === p.id)
    .map((ch, idx) => ({
      key: ch.id,
      peerId: ch.id,
      wgIndex: ch.wgInterfaceIndex || idx + 2,
      wgLabel: ch.wgInterfaceName || `wg${ch.wgInterfaceIndex || idx + 2}`,
      name: ch.name,
      assignedIp: ch.assignedIp,
      notes: ch.notes || '',
      origName: ch.name,
      origNotes: ch.notes || '',
      markedForDelete: false,
    }))
  showAdminPass.value = false
  showPeerModal.value = true
  if (templates.value.length === 0 && !templatesLoading.value) {
    void loadTemplates(true)
  }
}

function isRouterCapablePeer(p: VpnPeer): boolean {
  const nt = p.peerType
  return nt === 'SITE' || nt === 'MANAGEMENT'
}

function isMikrotikRscPeer(p: VpnPeer): boolean {
  return isRouterCapablePeer(p) && p.configFormat === 'MIKROTIK'
}

function isMikrotikRouterRoot(p: VpnPeer): boolean {
  return isRouterCapablePeer(p) && !p.parentPeerId && p.configFormat === 'MIKROTIK'
}

function childInterfaceCount(routerId: string): number {
  return allPeers.value.filter((p) => p.parentPeerId === routerId).length
}

function downloadTooltip(p: VpnPeer): string {
  if (isMikrotikRouterRoot(p)) {
    return t('platformAdmin.vpnPanel.tooltips.downloadFullRsc')
  }
  if (p.parentPeerId) {
    return t('platformAdmin.vpnPanel.tooltips.downloadSnippetRsc', { iface: p.wgInterfaceName || 'WireGuard' })
  }
  if (isMikrotikRscPeer(p)) {
    return t('platformAdmin.vpnPanel.tooltips.downloadMikrotikRsc')
  }
  return t('platformAdmin.vpnPanel.tooltips.downloadWgConf')
}

const deleteConfirmDescription = computed(() => {
  if (!peerToDelete.value) return ''
  const children = childInterfaceCount(peerToDelete.value.id)
  if (children > 0) {
    return t('platformAdmin.vpnPanel.confirm.deleteWithChildrenDesc', { count: children })
  }
  return t('platformAdmin.vpnPanel.confirm.deleteSingleDesc')
})

async function submitPeerForm() {
  if (!formName.value.trim() || formName.value.trim().length < 2) {
    toast.error(t('platformAdmin.vpnPanel.toast.nameMinLength'), t('siteAdmin.members.validationErrorTitle'))
    return
  }

  // Validate extra interface list entries before sending requests
  if (isRouterTypeForm.value && !editingChildInterface.value && formConfigFormat.value === 'MIKROTIK') {
    if (plannedExtraInterfacesCount.value > maxExtraWgInterfaces.value) {
      toast.error(
        t('platformAdmin.vpnPanel.toast.maxInterfaces', { max: maxExtraWgInterfaces.value }),
        t('siteAdmin.members.validationErrorTitle'),
      )
      return
    }
    for (const d of activeExtraDrafts.value) {
      const trimmed = d.name.trim()
      if (d.peerId && trimmed.length < 2) {
        toast.error(
          t('platformAdmin.vpnPanel.toast.ifaceNameMin', { iface: d.wgLabel }),
          t('siteAdmin.members.validationErrorTitle'),
        )
        return
      }
      if (!d.peerId && trimmed.length > 0 && trimmed.length < 2) {
        toast.error(
          t('platformAdmin.vpnPanel.toast.ifaceNameMinOrBlank', { iface: d.wgLabel }),
          t('siteAdmin.members.validationErrorTitle'),
        )
        return
      }
    }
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
      if (isRouterTypeForm.value) {
        payload.configFormat = formConfigFormat.value
        if (formConfigFormat.value === 'MIKROTIK') {
          payload.deviceTemplateKey = formDeviceTemplate.value
          if (selectedTemplate.value) {
            payload.deviceSettings = buildDeviceSettings(selectedTemplate.value)
          }
          if (formAdminPass.value) {
            payload.adminPassword = formAdminPass.value
          }
          if (activeExtraDrafts.value.length > 0) {
            payload.extraInterfaces = activeExtraDrafts.value.map((d) => ({
              name: d.name.trim(),
              assignedIp: d.assignedIp.trim(),
              notes: d.notes.trim(),
            }))
          }
        }
      }
      const res = await apiRequest<{
        peer: VpnPeer
        extraPeers?: VpnPeer[]
        config?: VpnPeerConfigDownload
        warnings?: string[]
      }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers`, {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      showPeerModal.value = false
      const extraCount = res.extraPeers?.length || 0
      toast.success(
        extraCount > 0
          ? t('platformAdmin.vpnPanel.toast.addedWithExtra', {
              name: res.peer.name,
              ip: res.peer.assignedIp,
              count: extraCount + 1,
            })
          : t('platformAdmin.vpnPanel.toast.addedSingle', {
              name: res.peer.name,
              ip: res.peer.assignedIp,
            }),
      )
      if (res.warnings?.length) {
        toast.warning(res.warnings.join(' '))
      }
      if (res.config) {
        activeConfig.value = res.config
      }
      await loadVPN(true)
    } else {
      const router = editingPeer.value
      const isRouterRootEdit = isRouterCapablePeer(router) && !router.parentPeerId

      // 1. Delete existing extra interfaces marked for removal first (allows mode switch if all removed)
      if (isRouterRootEdit) {
        const toDelete = extraInterfaceDrafts.value.filter((d) => Boolean(d.peerId) && d.markedForDelete)
        for (const d of toDelete) {
          await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${d.peerId}`, {
            method: 'DELETE',
          })
        }
      }

      // 2. Patch the primary endpoint
      const payload: Record<string, unknown> = {
        name: formName.value.trim(),
        notes: formNotes.value.trim(),
      }
      if (isRouterRootEdit) {
        payload.configFormat = formConfigFormat.value
        if (formConfigFormat.value === 'MIKROTIK') {
          payload.deviceTemplateKey = formDeviceTemplate.value
          if (selectedTemplate.value) {
            payload.deviceSettings = buildDeviceSettings(selectedTemplate.value)
          }
          if (formAdminPass.value) {
            payload.adminPassword = formAdminPass.value
          }
        }
      }
      await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${router.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      })

      // 3. Patch edited existing extra interfaces & create newly added extra interfaces
      const warnings: string[] = []
      let addedCount = 0
      let lastAddedConfig: VpnPeerConfigDownload | null = null
      if (isRouterRootEdit && formConfigFormat.value === 'MIKROTIK') {
        const existingToUpdate = extraInterfaceDrafts.value.filter(
          (d) =>
            Boolean(d.peerId) &&
            !d.markedForDelete &&
            (d.name.trim() !== (d.origName || '') || d.notes.trim() !== (d.origNotes || '')),
        )
        for (const d of existingToUpdate) {
          await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${d.peerId}`, {
            method: 'PATCH',
            body: JSON.stringify({
              name: d.name.trim(),
              notes: d.notes.trim(),
            }),
          })
        }

        const newDrafts = extraInterfaceDrafts.value.filter((d) => !d.peerId && !d.markedForDelete)
        for (const d of newDrafts) {
          const addPayload: Record<string, unknown> = {}
          if (d.name.trim()) addPayload.name = d.name.trim()
          if (d.assignedIp.trim()) addPayload.assignedIp = d.assignedIp.trim()
          if (d.notes.trim()) addPayload.notes = d.notes.trim()
          const addRes = await apiRequest<{
            peer: VpnPeer
            config?: VpnPeerConfigDownload
            warnings?: string[]
          }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${router.id}/interfaces`, {
            method: 'POST',
            body: JSON.stringify(addPayload),
          })
          addedCount += 1
          if (addRes.config) lastAddedConfig = addRes.config
          if (addRes.warnings?.length) warnings.push(...addRes.warnings)
        }
      }

      showPeerModal.value = false
      toast.success(
        addedCount > 0
          ? t('platformAdmin.vpnPanel.toast.updatedWithAdded', {
              name: formName.value.trim(),
              count: addedCount,
            })
          : t('platformAdmin.vpnPanel.toast.updatedSingle', { name: formName.value.trim() }),
      )
      if (warnings.length > 0) {
        toast.warning(warnings.join(' '))
      }
      if (addedCount === 1 && lastAddedConfig) {
        activeConfig.value = lastAddedConfig
      } else if (addedCount > 1) {
        try {
          activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
            `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${router.id}/config`,
          )
        } catch {
          // ignore if config fetch fails after save
        }
      }
      await loadVPN(true)
    }
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.saveFailed'))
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
    toast.success(
      res.peer.isEnabled
        ? t('platformAdmin.vpnPanel.toast.peerEnabled', { name: res.peer.name })
        : t('platformAdmin.vpnPanel.toast.peerDisabled', { name: res.peer.name }),
    )
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.peerStateFailed'))
  }
}

async function downloadPeerConfig(p: VpnPeer) {
  try {
    activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${p.id}/config`,
    )
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.fetchConfigFailed'))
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
    toast.success(t('platformAdmin.vpnPanel.toast.keysRotated', { name: target.name }))
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    if (res.config) {
      activeConfig.value = res.config
    }
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.rotateFailed'))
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
      toast.success(t('platformAdmin.vpnPanel.toast.peerRemoved', { name: target.name, ip: target.assignedIp }))
    }
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.deleteFailed'))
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
    toast.success(
      nextActive
        ? t('platformAdmin.vpnPanel.toast.serverStarted')
        : t('platformAdmin.vpnPanel.toast.serverStopped'),
    )
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.serverToggleFailed'))
  } finally {
    togglingServer.value = false
  }
}

async function restartVpnServer() {
  if (restartingServer.value) return
  restartingServer.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/restart`, { method: 'POST' })
    toast.success(t('platformAdmin.vpnPanel.toast.serverRestarted'))
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.serverRestartFailed'))
  } finally {
    restartingServer.value = false
  }
}

function peerTypeBadge(peerType: VpnPeerType) {
  switch (peerType) {
    case 'USER':
      return { label: t('platformAdmin.vpnPanel.peerTypes.USER'), cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30' }
    case 'MANAGEMENT':
      return { label: t('platformAdmin.vpnPanel.peerTypes.MANAGEMENT'), cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30' }
    case 'SITE':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SITE'), cls: 'bg-violet-500/15 text-violet-300 border-violet-500/30' }
    case 'SYSTEM_RELAY':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SYSTEM_RELAY'), cls: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30' }
    case 'SYSTEM_ADMIN':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SYSTEM_ADMIN'), cls: 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30' }
    default:
      return { label: peerType, cls: 'bg-slate-800 text-slate-300 border-slate-700' }
  }
}
</script>

<template>
  <div class="space-y-5">
    <div v-if="loading && !details" class="rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center text-xs text-slate-400">
      {{ t('platformAdmin.vpnPanel.loadingServer') }}
    </div>

    <template v-else-if="details">
      <!-- Managed VPN Server Header Card -->
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <ShieldCheck class="h-4 w-4 text-indigo-400" />
              <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.vpnPanel.serverTitle') }}</h2>
              <StatusBadge :status="(details.server.status as any) || 'UNKNOWN'" size="sm" />
              <span class="rounded border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300">
                {{ details.server.nodeName }}
              </span>
            </div>
            <p class="mt-1 hidden text-xs text-slate-400 md:block">
              {{ t('platformAdmin.vpnPanel.serverSubtitle') }}
            </p>
          </div>
          <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
            <button
              type="button"
              class="hidden h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:inline-flex"
              @click="loadVPN(false)"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
              {{ t('common.actions.refresh') }}
            </button>
            <button
              type="button"
              :disabled="restartingServer || !details.server.isActive"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-8"
              @click="restartVpnServer"
            >
              <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': restartingServer }" />
              {{ t('platformAdmin.vpnPanel.restart') }}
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
              {{ details.server.isActive ? t('platformAdmin.vpnPanel.stopVpn') : t('platformAdmin.vpnPanel.startVpn') }}
            </button>
          </div>
        </div>

        <dl class="mt-4 grid grid-cols-2 gap-2.5 text-xs sm:gap-4 lg:grid-cols-4">
          <div class="min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3">
            <dt class="text-[11px] text-slate-500 sm:text-xs">{{ t('platformAdmin.vpnPanel.publicEndpoint') }}</dt>
            <dd class="mt-1 truncate font-mono text-[11px] text-slate-100 sm:break-all sm:whitespace-normal sm:text-xs">
              {{ details.server.publicHost }}:{{ details.server.listenPort }}
            </dd>
          </div>
          <div class="hidden min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.vpnSubnetServerIp') }}</dt>
            <dd class="mt-1 font-mono text-slate-100">
              {{ details.server.subnetCidr }} <span class="text-slate-500">({{ details.server.serverIp }})</span>
            </dd>
          </div>
          <div class="min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3">
            <dt class="text-[11px] text-slate-500 sm:text-xs">{{ t('platformAdmin.vpnPanel.onlinePeers') }}</dt>
            <dd class="mt-1 font-mono text-[11px] tabular-nums text-slate-100 sm:text-xs">
              {{
                t('platformAdmin.vpnPanel.onlinePeersCount', {
                  connected: details.server.connectedPeers,
                  total: details.server.totalPeers,
                })
              }}
              <span class="hidden text-[11px] text-slate-400 md:block">
                RX {{ formatBytes(details.server.rxBytes) }} | TX {{ formatBytes(details.server.txBytes) }}
              </span>
            </dd>
          </div>
          <div class="hidden min-w-0 rounded-lg border border-slate-800/80 bg-slate-950/60 p-3 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.serverPublicKey', { mtu: details.server.mtu }) }}</dt>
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
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="text-sm font-semibold text-white">{{ t('platformAdmin.vpnPanel.endpointsTitle') }}</h3>
              <span
                v-if="siteLimits?.maxRouters !== undefined"
                class="rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
                :class="
                  physicalRouterCount >= effectiveMaxSiteRouters
                    ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                    : 'border-slate-700 bg-slate-950/70 text-slate-300'
                "
              >
                {{ t('platformAdmin.vpnPanel.routerLimitBadge', { used: physicalRouterCount, max: effectiveMaxSiteRouters }) }}
              </span>
              <span
                v-if="siteLimits?.maxRouters !== undefined"
                class="rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
                :class="
                  managementRouterCount >= effectiveMaxMgmtRouters
                    ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                    : 'border-slate-700 bg-slate-950/70 text-slate-300'
                "
              >
                {{ t('platformAdmin.vpnPanel.mgmtLimitBadge', { used: managementRouterCount, max: effectiveMaxMgmtRouters }) }}
              </span>
              <span
                v-if="siteLimits?.maxVpnUsers !== undefined"
                class="rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
                :class="
                  vpnUserCount >= effectiveMaxVpnUsers
                    ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                    : 'border-slate-700 bg-slate-950/70 text-slate-300'
                "
              >
                {{ t('platformAdmin.vpnPanel.vpnUserLimitBadge', { used: vpnUserCount, max: effectiveMaxVpnUsers }) }}
              </span>
            </div>
            <p class="mt-0.5 hidden text-[11px] text-slate-400 sm:block">
              {{ t('platformAdmin.vpnPanel.endpointsSubtitle') }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:w-auto"
            @click="openCreatePeerModal"
          >
            <Plus class="h-4 w-4" />
            {{ t('platformAdmin.vpnPanel.addEndpoint') }}
          </button>
        </div>

        <!-- Filters & Search -->
        <div class="flex flex-col gap-2.5 border-b border-slate-800/70 bg-slate-950/40 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5">
          <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto">
            <button
              v-for="tab in ([
                { id: 'ALL', label: t('platformAdmin.vpnPanel.filters.all', { count: allPeers.length }) },
                { id: 'SYSTEM', label: t('platformAdmin.vpnPanel.filters.system') },
                { id: 'USER', label: t('platformAdmin.vpnPanel.filters.user') },
                { id: 'MANAGEMENT', label: t('platformAdmin.vpnPanel.filters.management') },
                { id: 'SITE', label: t('platformAdmin.vpnPanel.filters.site') },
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
              :placeholder="t('platformAdmin.vpnPanel.searchPlaceholder')"
              class="h-8 w-full rounded-lg border border-slate-800 bg-slate-950 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none"
            />
          </div>
        </div>

        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div
            v-for="p in peersPag.paginatedItems.value"
            :key="p.id"
            class="space-y-2.5 p-4 text-xs"
            :class="{ 'bg-slate-950/35 pl-7': Boolean(p.parentPeerId) }"
          >
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" />
                  <span
                    class="inline-block h-2 w-2 shrink-0 rounded-full"
                    :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                  />
                  <span class="truncate text-sm font-semibold text-white" :class="{ 'line-through opacity-60': !p.isEnabled }">
                    {{ p.name }}
                  </span>
                </div>
                <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                  {{
                    t('platformAdmin.vpnPanel.interfaceOnRouter', {
                      iface: p.wgInterfaceName || 'wg',
                      router: p.parentPeerName || t('platformAdmin.vpnPanel.routerFallback'),
                    })
                  }}
                </p>
                <p v-if="p.notes" class="mt-0.5 break-words text-[11px] text-slate-400">{{ p.notes }}</p>
              </div>
              <div class="flex shrink-0 flex-wrap items-center justify-end gap-1">
                <span
                  class="rounded border px-1.5 py-0.5 font-mono text-[10px]"
                  :class="peerTypeBadge(p.peerType).cls"
                >
                  {{ peerTypeBadge(p.peerType).label }}
                </span>
                <span
                  v-if="isRouterCapablePeer(p) && p.configFormat === 'WIREGUARD'"
                  class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-sky-300"
                >
                  WG .conf
                </span>
              </div>
            </div>

            <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 font-mono text-[11px]">
              <span class="text-slate-200">{{ p.assignedIp }}</span>
              <span v-if="!p.isEnabled" class="text-rose-400">{{ t('platformAdmin.vpnPanel.disabled') }}</span>
              <span v-else-if="p.connected" class="text-emerald-300">
                {{ t('platformAdmin.vpnPanel.onlineDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
              </span>
              <span v-else class="text-slate-400">
                {{
                  p.handshakeAgeSeconds !== undefined
                    ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                    : t('platformAdmin.vpnPanel.offline')
                }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 pt-0.5">
              <button
                v-if="p.canDownloadConfig"
                type="button"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-2.5 text-[11px] font-medium text-indigo-200 hover:bg-indigo-500/25"
                :title="downloadTooltip(p)"
                @click="downloadPeerConfig(p)"
              >
                <Download class="h-3.5 w-3.5" />
                {{ isMikrotikRscPeer(p) ? '.rsc' : '.conf' }}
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
                {{ p.isEnabled ? t('platformAdmin.vpnPanel.disable') : t('platformAdmin.vpnPanel.enable') }}
              </button>
              <div class="ml-auto flex items-center gap-1.5">
                <button
                  v-if="isMikrotikRouterRoot(p)"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-indigo-300"
                  @click="routerPeer = p"
                >
                  <Router class="h-3.5 w-3.5" />
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-white"
                  @click="openEditPeerModal(p)"
                >
                  <Pencil class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-amber-300"
                  @click="peerToRotate = p"
                >
                  <KeyRound class="h-3.5 w-3.5" />
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
                  class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                  @click="peerToDelete = p"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </div>
          <div v-if="filteredPeers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.vpnPanel.emptyFiltered') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-2.5 sm:px-5">{{ t('platformAdmin.vpnPanel.table.endpoint') }}</th>
                <th class="px-4 py-2.5">{{ t('platformAdmin.vpnPanel.table.type') }}</th>
                <th class="px-4 py-2.5">{{ t('platformAdmin.vpnPanel.table.vpnIp') }}</th>
                <th class="px-4 py-2.5">{{ t('platformAdmin.vpnPanel.table.liveStatus') }}</th>
                <th class="px-4 py-2.5 text-right">{{ t('platformAdmin.vpnPanel.table.rxTx') }}</th>
                <th class="px-4 py-2.5 text-right sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr
                v-for="p in peersPag.paginatedItems.value"
                :key="p.id"
                class="hover:bg-slate-800/30"
                :class="{ 'bg-slate-950/35': Boolean(p.parentPeerId) }"
              >
                <td class="px-4 py-3 sm:px-5" :class="{ 'pl-8 sm:pl-10': Boolean(p.parentPeerId) }">
                  <div class="flex items-center gap-2">
                    <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" />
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
                      {{ t('platformAdmin.vpnPanel.systemBadge') }}
                    </span>
                  </div>
                  <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                    {{
                      t('platformAdmin.vpnPanel.extraInterfaceOnRouter', {
                        iface: p.wgInterfaceName || 'wg',
                        router: p.parentPeerName || t('platformAdmin.vpnPanel.routerFallback'),
                      })
                    }}
                  </p>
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
                      v-if="isRouterCapablePeer(p) && p.configFormat === 'WIREGUARD'"
                      class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-sky-300"
                    >
                      WG .conf
                    </span>
                    <span
                      v-else-if="isRouterCapablePeer(p) && !p.parentPeerId && p.deviceTemplateKey"
                      class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                    >
                      {{ p.deviceTemplateKey }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">{{ p.assignedIp }}</td>
                <td class="px-4 py-3 font-mono text-[11px]">
                  <span v-if="!p.isEnabled" class="text-rose-400">{{ t('platformAdmin.vpnPanel.disabled') }}</span>
                  <span v-else-if="p.connected" class="text-emerald-300">
                    {{ t('platformAdmin.vpnPanel.onlineDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
                  </span>
                  <span v-else class="text-slate-400">
                    {{
                      p.handshakeAgeSeconds !== undefined
                        ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                        : t('platformAdmin.vpnPanel.neverConnected')
                    }}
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
                      :title="downloadTooltip(p)"
                      @click="downloadPeerConfig(p)"
                    >
                      <Download class="h-3 w-3" />
                      {{ isMikrotikRscPeer(p) ? '.rsc' : '.conf' }}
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
                      {{ p.isEnabled ? t('platformAdmin.vpnPanel.disable') : t('platformAdmin.vpnPanel.enable') }}
                    </button>
                    <button
                      v-if="isMikrotikRouterRoot(p)"
                      type="button"
                      :title="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                      :aria-label="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-indigo-300"
                      @click="routerPeer = p"
                    >
                      <Router class="h-3 w-3" />
                    </button>
                    <button
                      v-if="!p.isSystem"
                      type="button"
                      :title="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                      :aria-label="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-white"
                      @click="openEditPeerModal(p)"
                    >
                      <Pencil class="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      :title="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                      :aria-label="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700 hover:text-amber-300"
                      @click="peerToRotate = p"
                    >
                      <KeyRound class="h-3 w-3" />
                    </button>
                    <button
                      v-if="!p.isSystem"
                      type="button"
                      :title="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
                      :aria-label="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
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
                  {{ t('platformAdmin.vpnPanel.emptyFiltered') }}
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
              {{ editingPeer ? t('platformAdmin.vpnPanel.modal.editTitle', { name: editingPeer.name }) : t('platformAdmin.vpnPanel.modal.addTitle') }}
            </h2>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showPeerModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <form class="mt-4 space-y-4" @submit.prevent="submitPeerForm">
            <div v-if="!editingPeer">
              <label class="mb-1.5 block text-xs text-slate-400">{{ t('platformAdmin.vpnPanel.modal.endpointType') }}</label>
              <div class="grid grid-cols-3 gap-2">
                <button
                  v-for="opt in ([
                    { value: 'USER', label: t('platformAdmin.vpnPanel.filters.user') },
                    { value: 'MANAGEMENT', label: t('platformAdmin.vpnPanel.filters.management') },
                    { value: 'SITE', label: t('platformAdmin.vpnPanel.filters.site') },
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
              <p class="mt-1.5 text-[11px] text-slate-400">
                <template v-if="formType === 'USER'">
                  {{ t('platformAdmin.vpnPanel.modal.poolUserDesc') }}
                </template>
                <template v-else-if="formType === 'MANAGEMENT'">
                  {{ t('platformAdmin.vpnPanel.modal.poolManagementDesc') }}
                </template>
                <template v-else>
                  {{ t('platformAdmin.vpnPanel.modal.poolSiteDesc') }}
                </template>
              </p>
            </div>

            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('platformAdmin.vpnPanel.modal.endpointName') }}</label>
                <input
                  v-model="formName"
                  :placeholder="t('platformAdmin.vpnPanel.modal.endpointNamePlaceholder')"
                  class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">
                  {{ editingPeer ? t('platformAdmin.vpnPanel.modal.vpnIpFixed') : t('platformAdmin.vpnPanel.modal.vpnIpOptional') }}
                </label>
                <input
                  v-model="formAssignedIp"
                  :disabled="Boolean(editingPeer)"
                  :placeholder="t('platformAdmin.vpnPanel.modal.autoAssignPlaceholder')"
                  class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-indigo-500 focus:outline-none disabled:opacity-60"
                />
              </div>
            </div>

            <!-- Child WG interface info banner -->
            <div
              v-if="editingChildInterface"
              class="rounded-xl border border-violet-500/25 bg-violet-950/15 p-3.5 text-xs text-slate-300"
            >
              <i18n-t keypath="platformAdmin.vpnPanel.modal.childBanner" tag="span">
                <template #iface>
                  <span class="font-mono font-semibold text-violet-300">{{ editingPeer?.wgInterfaceName || 'wg' }}</span>
                </template>
                <template #router>
                  <span class="font-semibold text-white">{{ editingPeer?.parentPeerName || t('platformAdmin.vpnPanel.parentRouterFallback') }}</span>
                </template>
              </i18n-t>
            </div>

            <!-- Config Format & MikroTik Router Settings (identical for MANAGEMENT and SITE) -->
            <div
              v-else-if="isRouterTypeForm"
              class="space-y-3 rounded-xl border border-violet-500/25 bg-violet-950/15 p-3.5"
            >
              <div>
                <label class="mb-1.5 block text-xs font-medium text-violet-200">{{ t('platformAdmin.vpnPanel.modal.configFormat') }}</label>
                <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <button
                    type="button"
                    class="rounded-lg border px-3 py-2 text-center text-xs font-semibold transition"
                    :class="
                      formConfigFormat === 'MIKROTIK'
                        ? 'border-violet-400 bg-violet-500/20 text-white'
                        : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                    "
                    @click="formConfigFormat = 'MIKROTIK'"
                  >
                    {{ t('platformAdmin.vpnPanel.modal.formatMikrotik') }}
                  </button>
                  <button
                    type="button"
                    :disabled="remainingExistingChildCount > 0"
                    class="rounded-lg border px-3 py-2 text-center text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-50"
                    :class="
                      formConfigFormat === 'WIREGUARD'
                        ? 'border-sky-400 bg-sky-500/20 text-white'
                        : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                    "
                    @click="formConfigFormat = 'WIREGUARD'"
                  >
                    {{ t('platformAdmin.vpnPanel.modal.formatWireguard') }}
                  </button>
                </div>
                <p v-if="remainingExistingChildCount > 0" class="mt-1.5 text-[11px] text-amber-300">
                  {{ t('platformAdmin.vpnPanel.modal.removeExtraBeforeSwitch', { count: remainingExistingChildCount }) }}
                </p>
              </div>

              <template v-if="formConfigFormat === 'MIKROTIK'">
                <div>
                  <label class="mb-1 block text-xs text-slate-300">{{ t('platformAdmin.vpnPanel.modal.deviceType') }}</label>
                  <CustomSelect
                    v-model="formDeviceTemplate"
                    :options="templateOptions"
                    :disabled="templatesLoading || templateOptions.length === 0"
                    :placeholder="templatesLoading ? t('platformAdmin.vpnPanel.modal.loadingBoards') : t('platformAdmin.vpnPanel.modal.selectBoard')"
                    :aria-label="t('platformAdmin.vpnPanel.modal.deviceType')"
                  />
                </div>

                <div
                  v-if="!selectedTemplate"
                  class="flex items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200"
                >
                  <span>
                    {{
                      templatesLoading
                        ? t('platformAdmin.vpnPanel.modal.loadingTemplates')
                        : t('platformAdmin.vpnPanel.modal.templatesLoadFailedMsg')
                    }}
                  </span>
                  <button
                    v-if="templatesLoadFailed && !templatesLoading"
                    type="button"
                    class="shrink-0 rounded border border-amber-400/40 bg-amber-500/15 px-2 py-0.5 font-medium text-amber-100 hover:bg-amber-500/25"
                    @click="loadTemplates(true)"
                  >
                    {{ t('common.actions.retry') }}
                  </button>
                </div>

                <template v-else>
                <!-- Setup group: LAN (every MikroTik device type) -->
                <div class="space-y-2 border-t border-violet-500/20 pt-3">
                  <p class="text-xs font-medium text-slate-200">{{ t('platformAdmin.vpnPanel.modal.localNetworkLan') }}</p>
                  <div>
                    <label class="mb-1 block text-xs text-slate-300">{{ t('platformAdmin.vpnPanel.modal.lanSubnet') }}</label>
                    <input
                      v-model="formLanSubnet"
                      :placeholder="selectedTemplate.defaultLanSubnet || '192.168.42.0/24'"
                      autocomplete="off"
                      spellcheck="false"
                      class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-violet-400 focus:outline-none"
                    />
                    <p class="mt-1 text-[11px] text-slate-400">
                      <i18n-t keypath="platformAdmin.vpnPanel.modal.lanSubnetHint" tag="span">
                        <template #defaultSubnet>
                          <span class="font-mono">{{ selectedTemplate.defaultLanSubnet || '192.168.42.0/24' }}</span>
                        </template>
                      </i18n-t>
                    </p>
                  </div>
                </div>

                <!-- Setup group: wired WAN port (only device types that have one) -->
                <div v-if="selectedTemplate.wanInterface" class="space-y-2 border-t border-violet-500/20 pt-3">
                  <p class="text-xs font-medium text-slate-200">
                    <i18n-t keypath="platformAdmin.vpnPanel.modal.wanPort" tag="span">
                      <template #iface>
                        <span class="font-mono">{{ selectedTemplate.wanInterface }}</span>
                      </template>
                    </i18n-t>
                  </p>
                  <div class="grid grid-cols-2 gap-2">
                    <button
                      v-for="mode in (['DHCP', 'STATIC'] as const)"
                      :key="mode"
                      type="button"
                      class="rounded-lg border px-3 py-2 text-center text-xs font-semibold transition"
                      :class="
                        formWanMode === mode
                          ? 'border-violet-400 bg-violet-500/20 text-white'
                          : 'border-slate-700 bg-slate-950 text-slate-400 hover:text-slate-200'
                      "
                      @click="formWanMode = mode"
                    >
                      {{ mode === 'DHCP' ? t('platformAdmin.vpnPanel.modal.dhcpClient') : t('platformAdmin.vpnPanel.modal.staticIp') }}
                    </button>
                  </div>
                  <div v-if="formWanMode === 'STATIC'" class="grid gap-2 sm:grid-cols-2">
                    <div>
                      <label class="mb-1 block text-xs text-slate-300">{{ t('platformAdmin.vpnPanel.modal.wanAddressPrefix') }}</label>
                      <input
                        v-model="formWanAddress"
                        placeholder="203.0.113.10/24"
                        autocomplete="off"
                        spellcheck="false"
                        class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-violet-400 focus:outline-none"
                      />
                    </div>
                    <div>
                      <label class="mb-1 block text-xs text-slate-300">{{ t('platformAdmin.vpnPanel.modal.gateway') }}</label>
                      <input
                        v-model="formWanGateway"
                        placeholder="203.0.113.1"
                        autocomplete="off"
                        spellcheck="false"
                        class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-violet-400 focus:outline-none"
                      />
                    </div>
                    <div class="sm:col-span-2">
                      <label class="mb-1 block text-xs text-slate-300">{{ t('platformAdmin.vpnPanel.modal.dnsServers') }}</label>
                      <input
                        v-model="formWanDns"
                        placeholder="1.1.1.1, 8.8.8.8"
                        autocomplete="off"
                        spellcheck="false"
                        class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-violet-400 focus:outline-none"
                      />
                      <p class="mt-1 text-[11px] text-slate-400">{{ t('platformAdmin.vpnPanel.modal.wanNoOverlapHint') }}</p>
                    </div>
                  </div>
                </div>
                </template>
                <div>
                  <div class="mb-1 flex items-center justify-between">
                    <label class="text-xs text-slate-300">
                      {{ editingPeer ? t('platformAdmin.vpnPanel.modal.adminPasswordEdit') : t('platformAdmin.vpnPanel.modal.adminPassword') }}
                    </label>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 text-[11px] font-medium text-violet-300 hover:text-violet-200"
                      @click="generatePassword"
                    >
                      <Sparkles class="h-3 w-3" /> {{ t('platformAdmin.vpnPanel.modal.generateStrong') }}
                    </button>
                  </div>
                  <div class="relative">
                    <input
                      v-model="formAdminPass"
                      :type="showAdminPass ? 'text' : 'password'"
                      :placeholder="t('platformAdmin.vpnPanel.modal.adminPasswordPlaceholder')"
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

                <!-- Unified Extra WireGuard Interfaces List (Create & Edit) -->
                <div class="space-y-2.5 border-t border-violet-500/20 pt-3">
                  <div class="flex items-center justify-between gap-2">
                    <div>
                      <p class="text-xs font-medium text-slate-200">
                        {{
                          t('platformAdmin.vpnPanel.modal.extraInterfacesTitle', {
                            current: plannedExtraInterfacesCount,
                            max: maxExtraWgInterfaces,
                          })
                        }}
                      </p>
                      <p class="text-[11px] text-slate-400">
                        {{ t('platformAdmin.vpnPanel.modal.extraInterfacesHint') }}
                      </p>
                    </div>
                    <button
                      type="button"
                      :disabled="plannedExtraInterfacesCount >= maxExtraWgInterfaces"
                      class="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg border border-violet-500/40 bg-violet-500/15 px-2.5 text-xs font-medium text-violet-200 transition hover:bg-violet-500/25 disabled:cursor-not-allowed disabled:opacity-40"
                      @click="addExtraInterfaceDraft"
                    >
                      <Plus class="h-3.5 w-3.5" />
                      {{ t('platformAdmin.vpnPanel.modal.addInterface') }}
                    </button>
                  </div>

                  <div v-if="extraInterfaceDrafts.length > 0" class="space-y-2">
                    <div
                      v-for="draft in extraInterfaceDrafts"
                      :key="draft.key"
                      class="rounded-lg border p-2.5 transition"
                      :class="
                        draft.markedForDelete
                          ? 'border-rose-500/30 bg-rose-950/20 opacity-65'
                          : 'border-slate-800 bg-slate-950/75'
                      "
                    >
                      <div class="mb-2 flex items-center justify-between gap-2">
                        <div class="flex items-center gap-2">
                          <span class="rounded bg-violet-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-violet-300">
                            {{ draft.wgLabel }}
                          </span>
                          <span v-if="!draft.peerId" class="font-mono text-[10px] text-emerald-300">
                            {{ t('platformAdmin.vpnPanel.modal.newBadge') }}
                          </span>
                          <span v-else-if="draft.markedForDelete" class="font-mono text-[10px] text-rose-300">
                            {{ t('platformAdmin.vpnPanel.modal.willRemoveOnSave') }}
                          </span>
                        </div>
                        <button
                          type="button"
                          class="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] transition"
                          :class="
                            draft.markedForDelete
                              ? 'text-slate-300 hover:bg-slate-800 hover:text-white'
                              : 'text-rose-300 hover:bg-rose-500/15'
                          "
                          @click="removeExtraInterfaceDraft(draft)"
                        >
                          <template v-if="draft.markedForDelete">{{ t('platformAdmin.vpnPanel.modal.undo') }}</template>
                          <template v-else>
                            <Trash2 class="h-3 w-3" />
                            {{ t('platformAdmin.sites.createSiteModal.remove') }}
                          </template>
                        </button>
                      </div>

                      <div class="grid gap-2 sm:grid-cols-2">
                        <input
                          v-model="draft.name"
                          :disabled="Boolean(draft.markedForDelete)"
                          :placeholder="`${formName.trim() || t('platformAdmin.vpnPanel.modal.routerPlaceholderFallback')} - ${draft.wgLabel}`"
                          class="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white placeholder:text-slate-500 focus:border-violet-400 focus:outline-none disabled:opacity-50"
                        />
                        <input
                          v-model="draft.assignedIp"
                          :disabled="Boolean(draft.peerId) || Boolean(draft.markedForDelete)"
                          :placeholder="draft.peerId ? draft.assignedIp : t('platformAdmin.vpnPanel.modal.vpnIpAutoPlaceholder')"
                          class="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white placeholder:text-slate-500 focus:border-violet-400 focus:outline-none disabled:opacity-50"
                        />
                      </div>
                      <input
                        v-model="draft.notes"
                        :disabled="Boolean(draft.markedForDelete)"
                        :placeholder="t('platformAdmin.vpnPanel.modal.notesOptional')"
                        class="mt-2 w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white placeholder:text-slate-500 focus:border-violet-400 focus:outline-none disabled:opacity-50"
                      />
                    </div>
                  </div>
                </div>
              </template>
            </div>

            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('platformAdmin.vpnPanel.modal.notesOptional') }}</label>
              <input
                v-model="formNotes"
                :placeholder="t('platformAdmin.vpnPanel.modal.notesPlaceholder')"
                class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>

            <div class="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                class="inline-flex h-9 items-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 hover:bg-slate-800"
                @click="showPeerModal = false"
              >
                {{ t('common.actions.cancel') }}
              </button>
              <button
                type="submit"
                :disabled="savingPeer"
                class="inline-flex h-9 items-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white hover:bg-indigo-400 disabled:opacity-50"
              >
                {{
                  savingPeer
                    ? t('platformAdmin.vpnPanel.modal.applyingLive')
                    : editingPeer
                      ? t('platformAdmin.vpnPanel.modal.saveChanges')
                      : t('platformAdmin.vpnPanel.modal.createEndpoint')
                }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>

    <!-- Config Download / Copy Modal -->
    <VpnConfigModal :config="activeConfig" @close="activeConfig = null" />

    <!-- MikroTik router version / update dialog -->
    <RouterInfoModal :site-id="siteId" :peer="routerPeer" @close="routerPeer = null" />

    <!-- Confirm Start/Stop Managed VPN Server -->
    <ConfirmActionModal
      :open="confirmToggleVpn"
      :title="details?.server.isActive ? t('platformAdmin.vpnPanel.confirm.stopServerTitle') : t('platformAdmin.vpnPanel.confirm.startServerTitle')"
      :item-name="details ? `${details.server.publicHost}:${details.server.listenPort}` : ''"
      :description="
        details?.server.isActive
          ? t('platformAdmin.vpnPanel.confirm.stopServerDesc')
          : t('platformAdmin.vpnPanel.confirm.startServerDesc')
      "
      :confirm-label="details?.server.isActive ? t('platformAdmin.vpnPanel.confirm.stopServerAction') : t('platformAdmin.vpnPanel.confirm.startServerAction')"
      :tone="details?.server.isActive ? 'danger' : 'success'"
      :busy="togglingServer"
      @close="confirmToggleVpn = false"
      @confirm="confirmToggleServerActive"
    />

    <!-- Confirm Key Rotation -->
    <ConfirmActionModal
      :open="Boolean(peerToRotate)"
      :title="t('platformAdmin.vpnPanel.confirm.rotateTitle')"
      :item-name="peerToRotate ? `${peerToRotate.name} (${peerToRotate.assignedIp})` : ''"
      :description="t('platformAdmin.vpnPanel.confirm.rotateDesc')"
      :confirm-label="t('platformAdmin.vpnPanel.confirm.rotateAction')"
      tone="warning"
      :busy="rotating"
      @close="peerToRotate = null"
      @confirm="confirmRotatePeer"
    />

    <!-- Confirm Delete Endpoint -->
    <DeleteConfirmModal
      :open="Boolean(peerToDelete)"
      :title="t('platformAdmin.vpnPanel.confirm.deleteTitle')"
      :item-name="peerToDelete ? `${peerToDelete.name} (${peerToDelete.assignedIp})` : ''"
      :description="deleteConfirmDescription"
      @close="peerToDelete = null"
      @confirm="confirmDeletePeer"
    />
  </div>
</template>
