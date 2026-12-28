<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Eye, EyeOff, Plus, Sparkles, Trash2 } from 'lucide-vue-next'
import { ApiError, apiRequest, mayHaveBeenSaved } from '../services/api'
import { useToastStore } from '../stores/toast'
import type {
  MikrotikSettings,
  MikrotikTemplateSummary,
  SiteLimits,
  SiteVpnDetails,
  VpnConfigFormat,
  VpnPeer,
  VpnPeerConfigDownload,
} from '../types/iam'
import BaseModal from './BaseModal.vue'
import CustomSelect, { type SelectOption } from './CustomSelect.vue'

const props = defineProps<{
  open: boolean
  siteId: string
  /** The endpoint to edit, or null to add one. */
  peer: VpnPeer | null
  /** All endpoints of the site: the extra interfaces of a router are endpoints of their own. */
  peers: VpnPeer[]
  siteLimits?: SiteLimits
}>()

const emit = defineEmits<{
  close: []
  /** A config the user has to install now. */
  config: [config: VpnPeerConfigDownload]
  changed: []
}>()

const { t } = useI18n()
const toast = useToastStore()

const maxExtraWgInterfaces = computed(() =>
  props.siteLimits?.maxChildPeersPerRouter !== undefined ? Math.min(5, props.siteLimits.maxChildPeersPerRouter) : 3,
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
  /** Created since the dialog was opened. */
  added?: boolean
  /** Sent, but no usable answer came back: the server may or may not have created it. */
  unconfirmed?: boolean
}

interface CreatedPeer {
  peer: VpnPeer
  extraPeers?: VpnPeer[]
  config?: VpnPeerConfigDownload
  warnings?: string[]
}

let draftSeq = 0
/** The endpoint that was sent without a clear answer: the server may or may not have created it. */
let unconfirmedPeer: { body: string; name: string; peerType: string; known: Set<string> } | null = null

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
const editingChildInterface = computed(() => Boolean(props.peer?.parentPeerId))
const activeExtraDrafts = computed(() => extraInterfaceDrafts.value.filter((d) => !d.markedForDelete))
const plannedExtraInterfacesCount = computed(() => activeExtraDrafts.value.length)
const remainingExistingChildCount = computed(() =>
  extraInterfaceDrafts.value.filter((d) => Boolean(d.peerId) && !d.markedForDelete).length,
)
const templates = ref<MikrotikTemplateSummary[]>([])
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

function generatePassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%*+-_'
  const arr = new Uint32Array(18)
  crypto.getRandomValues(arr)
  formAdminPass.value = Array.from(arr, (n) => chars[n % chars.length]).join('')
  showAdminPass.value = true
}

function recomputeNewDraftLabels() {
  let maxExisting = props.peer?.wgInterfaceIndex || 1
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

function resetForm() {
  formType.value = 'USER'
  formName.value = ''
  formAssignedIp.value = ''
  formNotes.value = ''
  formConfigFormat.value = 'MIKROTIK'
  formDeviceTemplate.value = templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  loadDeviceSettings()
  extraInterfaceDrafts.value = []
}

function draftFromPeer(ch: VpnPeer, fallbackIndex: number): ExtraInterfaceDraft {
  const wgIndex = ch.wgInterfaceIndex || fallbackIndex
  return {
    key: ch.id,
    peerId: ch.id,
    wgIndex,
    wgLabel: ch.wgInterfaceName || `wg${wgIndex}`,
    name: ch.name,
    assignedIp: ch.assignedIp,
    notes: ch.notes || '',
    origName: ch.name,
    origNotes: ch.notes || '',
    markedForDelete: false,
  }
}

/** Looks up whether the interface without an answer exists after all, so it is never created twice. */
async function resolveUnconfirmedDraft(routerId: string) {
  // Interfaces are sent one by one and the first failure stops the save, so there is at most one.
  const draft = extraInterfaceDrafts.value.find((d) => d.unconfirmed)
  if (!draft) return
  const { peers } = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn`)
  const known = new Set(extraInterfaceDrafts.value.map((d) => d.peerId))
  const created = peers.find((p) => p.parentPeerId === routerId && !known.has(p.id))
  if (!created) return
  // What was typed since then is kept and saved as a change.
  Object.assign(draft, draftFromPeer(created, draft.wgIndex || 2), {
    name: draft.name.trim() || created.name,
    notes: draft.notes,
    added: true,
    unconfirmed: false,
  })
}

/** Looks up whether the endpoint without an answer exists after all, so it is never created twice. */
async function findUnconfirmedPeer(): Promise<CreatedPeer | null> {
  const sent = unconfirmedPeer
  if (!sent) return null
  const vpnPath = `/api/v1/iam/admin/sites/${props.siteId}/vpn`
  const { peers } = await apiRequest<SiteVpnDetails>(vpnPath)
  const peer = peers.find(
    (p) => !sent.known.has(p.id) && !p.parentPeerId && p.peerType === sent.peerType && p.name === sent.name,
  )
  if (!peer) return null
  return {
    peer,
    extraPeers: peers.filter((p) => p.parentPeerId === peer.id),
    // Without it the endpoint is still there, and its config can be downloaded from the list.
    config: await apiRequest<VpnPeerConfigDownload>(`${vpnPath}/peers/${peer.id}/config`).catch(() => undefined),
  }
}

function loadPeer(p: VpnPeer) {
  const nt = p.peerType
  formType.value = nt === 'MANAGEMENT' || nt === 'SITE' ? nt : 'USER'
  formName.value = p.name
  formAssignedIp.value = p.assignedIp
  formNotes.value = p.notes || ''
  formConfigFormat.value = p.configFormat
  formDeviceTemplate.value = p.deviceTemplateKey || templates.value[0]?.key || 'hap-lite'
  formAdminPass.value = ''
  loadDeviceSettings(p.deviceSettings)
  extraInterfaceDrafts.value = props.peers
    .filter((ch) => ch.parentPeerId === p.id)
    .map((ch, idx) => draftFromPeer(ch, idx + 2))
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    showAdminPass.value = false
    unconfirmedPeer = null
    if (props.peer) loadPeer(props.peer)
    else resetForm()
    if (templates.value.length === 0 && !templatesLoading.value) {
      void loadTemplates(true)
    }
  },
)

onMounted(() => void loadTemplates())

async function submitPeerForm() {
  if (savingPeer.value) return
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
    if (!props.peer) {
      const name = formName.value.trim()
      const payload: Record<string, unknown> = {
        name,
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
      const body = JSON.stringify(payload)
      let res = await findUnconfirmedPeer()
      const editedSince = Boolean(res) && unconfirmedPeer?.body !== body
      if (!res) {
        unconfirmedPeer = { body, name, peerType: formType.value, known: new Set(props.peers.map((p) => p.id)) }
        res = await apiRequest<CreatedPeer>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers`, {
          method: 'POST',
          body,
        }).catch(async (err: unknown) => {
          if (!mayHaveBeenSaved(err)) unconfirmedPeer = null
          const created = await findUnconfirmedPeer().catch(() => null)
          if (!created) throw err
          return created
        })
      }
      unconfirmedPeer = null
      emit('close')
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
      if (editedSince) {
        toast.warning(t('platformAdmin.vpnPanel.toast.addedByEarlierTry', { name: res.peer.name }))
      }
      if (res.warnings?.length) {
        toast.warning(res.warnings.join(' '))
      }
      if (res.config) {
        emit('config', res.config)
      }
      emit('changed')
    } else {
      const router = props.peer
      const isRouterRootEdit = isRouterTypeForm.value && !router.parentPeerId

      // Each finished step is recorded in the drafts, so saving again after a failure does only what is left.
      await resolveUnconfirmedDraft(router.id)

      // 1. Delete existing extra interfaces marked for removal first (allows mode switch if all removed)
      if (isRouterRootEdit) {
        const toDelete = extraInterfaceDrafts.value.filter((d) => Boolean(d.peerId) && d.markedForDelete)
        for (const d of toDelete) {
          try {
            await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${d.peerId}`, {
              method: 'DELETE',
            })
          } catch (err) {
            // Already gone is what was asked for.
            if (!(err instanceof ApiError && err.status === 404)) throw err
          }
          extraInterfaceDrafts.value = extraInterfaceDrafts.value.filter((x) => x.key !== d.key)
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
      let lastAddedConfig: VpnPeerConfigDownload | null = null
      if (isRouterRootEdit && formConfigFormat.value === 'MIKROTIK') {
        const existingToUpdate = extraInterfaceDrafts.value.filter(
          (d) =>
            Boolean(d.peerId) &&
            !d.markedForDelete &&
            (d.name.trim() !== (d.origName || '') || d.notes.trim() !== (d.origNotes || '')),
        )
        for (const d of existingToUpdate) {
          const changes = { name: d.name.trim(), notes: d.notes.trim() }
          await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${d.peerId}`, {
            method: 'PATCH',
            body: JSON.stringify(changes),
          })
          d.origName = changes.name
          d.origNotes = changes.notes
        }

        const newDrafts = extraInterfaceDrafts.value.filter((d) => !d.peerId && !d.markedForDelete)
        for (const d of newDrafts) {
          const addPayload: Record<string, unknown> = {}
          if (d.name.trim()) addPayload.name = d.name.trim()
          if (d.assignedIp.trim()) addPayload.assignedIp = d.assignedIp.trim()
          if (d.notes.trim()) addPayload.notes = d.notes.trim()
          d.unconfirmed = true
          const addRes = await apiRequest<{
            peer: VpnPeer
            config?: VpnPeerConfigDownload
            warnings?: string[]
          }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${router.id}/interfaces`, {
            method: 'POST',
            body: JSON.stringify(addPayload),
          }).catch((err: unknown) => {
            if (!mayHaveBeenSaved(err)) d.unconfirmed = false
            throw err
          })
          Object.assign(d, draftFromPeer(addRes.peer, d.wgIndex || 2), { added: true, unconfirmed: false })
          if (addRes.config) lastAddedConfig = addRes.config
          if (addRes.warnings?.length) warnings.push(...addRes.warnings)
        }
      }

      const addedCount = extraInterfaceDrafts.value.filter((d) => d.added).length
      let config = addedCount === 1 ? lastAddedConfig : null
      if (addedCount > 0 && !config) {
        // The save itself is done: without the config here, it can be downloaded from the list.
        config = await apiRequest<VpnPeerConfigDownload>(
          `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${router.id}/config`,
        ).catch(() => null)
      }
      emit('close')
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
      if (config) {
        emit('config', config)
      }
      emit('changed')
    }
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.saveFailed'))
    // Part of an edit may have been saved already.
    if (props.peer) {
      // If this fails too, the next save looks it up before it sends anything.
      await resolveUnconfirmedDraft(props.peer.id).catch(() => {})
      emit('changed')
    }
  } finally {
    savingPeer.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    :title="peer ? t('platformAdmin.vpnPanel.modal.editTitle', { name: peer.name }) : t('platformAdmin.vpnPanel.modal.addTitle')"
    max-width="lg"
    :busy="savingPeer"
    @close="emit('close')"
  >
    <form class="flex min-h-0 flex-1 flex-col" @submit.prevent="submitPeerForm">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
        <div v-if="!peer">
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
              {{ peer ? t('platformAdmin.vpnPanel.modal.vpnIpFixed') : t('platformAdmin.vpnPanel.modal.vpnIpOptional') }}
            </label>
            <input
              v-model="formAssignedIp"
              :disabled="Boolean(peer)"
              :placeholder="t('platformAdmin.vpnPanel.modal.autoAssignPlaceholder')"
              class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-indigo-500 focus:outline-none disabled:opacity-60"
            />
          </div>
        </div>

        <!-- Child WG interface info banner -->
        <div
          v-if="editingChildInterface"
          class="rounded-lg border border-violet-500/25 bg-violet-950/15 p-3.5 text-xs text-slate-300"
        >
          <i18n-t keypath="platformAdmin.vpnPanel.modal.childBanner" tag="span">
            <template #iface>
              <span class="font-mono font-semibold text-violet-300">{{ peer?.wgInterfaceName || 'wg' }}</span>
            </template>
            <template #router>
              <span class="font-semibold text-white">{{ peer?.parentPeerName || t('platformAdmin.vpnPanel.parentRouterFallback') }}</span>
            </template>
          </i18n-t>
        </div>

        <!-- Config Format & MikroTik Router Settings (identical for MANAGEMENT and SITE) -->
        <div
          v-else-if="isRouterTypeForm"
          class="space-y-3 rounded-lg border border-violet-500/25 bg-violet-950/15 p-3.5"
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
                  {{ peer ? t('platformAdmin.vpnPanel.modal.adminPasswordEdit') : t('platformAdmin.vpnPanel.modal.adminPassword') }}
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
                      <span class="font-mono text-xs text-violet-300">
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
      </div>

      <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
        <button
          type="button"
          :disabled="savingPeer"
          class="inline-flex h-9 items-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 hover:bg-slate-800 disabled:opacity-50"
          @click="emit('close')"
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
              : peer
                ? t('platformAdmin.vpnPanel.modal.saveChanges')
                : t('platformAdmin.vpnPanel.modal.createEndpoint')
          }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
