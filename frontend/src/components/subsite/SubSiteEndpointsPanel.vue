<script lang="ts">
import { reactive } from 'vue'

// Survives tab unmount/remount so an in-flight PUT locks edits for this sub-site until it resolves.
const savingEndpointPortals = reactive(new Set<string>())
</script>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, RefreshCw } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, SiteVpnDetails, VpnPeer } from '../../types/iam'
import { formatBytes, formatDateTime } from '../../utils/format'
import { buildCidrExamplePlaceholder, validateSingleIpv4OrCidr } from '../../utils/cidr'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'

const props = withDefaults(
  defineProps<{
    portal: PortalDetail
    parentSiteId: string
    apiScope: 'operator' | 'admin'
    accent?: 'amber' | 'indigo'
    onUpdated?: (portal: PortalDetail) => void
  }>(),
  {
    accent: 'amber',
    onUpdated: undefined,
  },
)

const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const vpnPeers = ref<VpnPeer[]>([])
const vpnLoaded = ref(false)
const loadingVpn = ref(false)
const vpnLoadError = ref<string | null>(null)
const selectedPeerId = ref('')

const newCidr = ref('')
const newCidrLabel = ref('')
const cidrSubmitted = ref(false)
const savingEndpoints = computed(() => savingEndpointPortals.has(props.portal.id))

const primaryBtnClass = computed(() =>
  props.accent === 'indigo'
    ? 'bg-indigo-500 text-white hover:bg-indigo-400'
    : 'bg-amber-500 text-slate-950 hover:bg-amber-400',
)

const focusBorderClass = computed(() =>
  props.accent === 'indigo' ? 'focus:border-indigo-500' : 'focus:border-amber-400',
)

const endpointsApiUrl = computed(() =>
  props.apiScope === 'admin'
    ? `/api/v1/iam/admin/sites/${props.parentSiteId}/portals/${props.portal.id}/endpoints`
    : `/api/v1/iam/sites/${props.parentSiteId}/operator/portals/${props.portal.id}/endpoints`,
)

const peersApiUrl = computed(() =>
  props.apiScope === 'admin'
    ? `/api/v1/iam/admin/sites/${props.parentSiteId}/vpn`
    : `/api/v1/iam/sites/${props.parentSiteId}/operator/vpn/peers`,
)

const eligiblePeers = computed(() =>
  vpnPeers.value.filter((p) => p.peerType === 'SITE' || p.peerType === 'MANAGEMENT'),
)

const attachedPeerIds = computed(() => {
  const set = new Set<string>()
  for (const ep of props.portal.endpoints) {
    if (ep.vpnPeerId) set.add(ep.vpnPeerId)
  }
  return set
})

const unattachedPeerOptions = computed<SelectOption<string>[]>(() =>
  eligiblePeers.value
    .filter((p) => !attachedPeerIds.value.has(p.id))
    .map((p) => ({
      value: p.id,
      label: `${p.name} (${p.assignedIp}) - ${p.peerType}`,
    })),
)

const peerById = computed(() => {
  const map = new Map<string, VpnPeer>()
  for (const p of vpnPeers.value) map.set(p.id, p)
  return map
})

const cidrPlaceholder = computed(() =>
  buildCidrExamplePlaceholder(props.portal.parentLanSubnets, (a, b) =>
    t('siteAdmin.settings.subSite.endpoints.orJoiner', { a, b }),
  ),
)

function validateCidr(val: string): string | null {
  return validateSingleIpv4OrCidr(val, {
    required: t('siteAdmin.settings.subSite.endpoints.validation.required', { example: cidrPlaceholder.value }),
    invalidCidr: (value) => t('siteAdmin.settings.subSite.endpoints.validation.invalidCidr', { value }),
    invalidPrefix: (value) => t('siteAdmin.settings.subSite.endpoints.validation.invalidPrefix', { value }),
    prefixRange: t('siteAdmin.settings.subSite.endpoints.validation.prefixRange'),
    invalidIpv4OrCidr: (value) => t('siteAdmin.settings.subSite.endpoints.validation.invalidIpv4OrCidr', { value }),
  })
}

const newCidrErr = computed(() => (cidrSubmitted.value ? validateCidr(newCidr.value) : null))

async function loadParentPeers() {
  if (!props.parentSiteId || props.portal.parentVpnMode !== 'MANAGED') return
  loadingVpn.value = true
  vpnLoadError.value = null
  try {
    const res = await apiRequest<SiteVpnDetails>(peersApiUrl.value)
    vpnPeers.value = res.peers || []
    vpnLoaded.value = true
  } catch (err) {
    vpnLoadError.value = err instanceof Error ? err.message : t('siteAdmin.settings.subSite.toasts.loadPeersFailed')
  } finally {
    loadingVpn.value = false
  }
}

async function persistEndpoints(
  endpointsPayload: Array<{ vpnPeerId?: string; cidr?: string; label?: string }>,
  successMsg: string,
) {
  const portalId = props.portal.id
  if (savingEndpointPortals.has(portalId)) return
  savingEndpointPortals.add(portalId)
  try {
    const updated = await apiRequest<PortalDetail>(endpointsApiUrl.value, {
      method: 'PUT',
      body: JSON.stringify({ endpoints: endpointsPayload }),
    })
    // Callback prop instead of emit so parent state updates even if the user switched tabs mid-request.
    props.onUpdated?.(updated)
    toast.success(successMsg)
    if (updated.warnings?.length) {
      toast.warning(updated.warnings.join(' '))
    }
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('siteAdmin.settings.subSite.toasts.endpointsUpdateFailed'))
  } finally {
    savingEndpointPortals.delete(portalId)
  }
}

async function attachManagedPeer() {
  if (!selectedPeerId.value || savingEndpoints.value) return
  const peer = peerById.value.get(selectedPeerId.value)
  if (!peer) return
  const next = [
    ...props.portal.endpoints
      .filter((ep) => Boolean(ep.vpnPeerId))
      .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label })),
    { vpnPeerId: peer.id, label: peer.name },
  ]
  selectedPeerId.value = ''
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.peerAttached', { name: peer.name }))
}

async function removeManagedPeer(endpointId: string, label: string) {
  if (savingEndpoints.value) return
  const next = props.portal.endpoints
    .filter((ep) => ep.id !== endpointId && Boolean(ep.vpnPeerId))
    .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label }))
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.peerDetached', { name: label }))
}

async function addManualCidr() {
  if (savingEndpoints.value) return
  cidrSubmitted.value = true
  const err = validateCidr(newCidr.value)
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const cidrVal = newCidr.value.trim()
  const labelVal = newCidrLabel.value.trim()
  const next = [
    ...props.portal.endpoints.map((ep) => ({ cidr: ep.cidr, label: ep.label })),
    { cidr: cidrVal, label: labelVal || cidrVal },
  ]
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.cidrAdded', { cidr: cidrVal }))
  newCidr.value = ''
  newCidrLabel.value = ''
  cidrSubmitted.value = false
}

async function removeManualCidr(endpointId: string, cidr: string) {
  if (savingEndpoints.value) return
  const next = props.portal.endpoints
    .filter((ep) => ep.id !== endpointId)
    .map((ep) => ({ cidr: ep.cidr, label: ep.label }))
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.cidrRemoved', { cidr }))
}

watch(
  () => [props.parentSiteId, props.portal.id, props.portal.parentVpnMode],
  () => {
    vpnLoaded.value = false
    vpnPeers.value = []
    selectedPeerId.value = ''
    newCidr.value = ''
    newCidrLabel.value = ''
    cidrSubmitted.value = false
    if (props.portal.parentVpnMode === 'MANAGED') {
      void loadParentPeers()
    }
  },
)

onMounted(() => {
  if (props.portal.parentVpnMode === 'MANAGED') {
    void loadParentPeers()
  }
})
</script>

<template>
  <div class="space-y-5">
    <!-- Live Traffic Summary -->
    <section v-if="portal.tokenStats" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="grid grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-slate-800/80">
        <div class="p-3.5 sm:p-4">
          <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.activeStreams') }}</p>
          <p class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
            {{ portal.tokenStats.activeStreams }}
          </p>
        </div>
        <div class="border-l border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0">
          <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.trafficReceived') }}</p>
          <p class="mt-1 font-mono text-base font-semibold tabular-nums text-emerald-300">
            {{ formatBytes(portal.tokenStats.rxBytes) }}
          </p>
        </div>
        <div class="border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-t-0">
          <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.trafficSent') }}</p>
          <p class="mt-1 font-mono text-base font-semibold tabular-nums text-sky-300">
            {{ formatBytes(portal.tokenStats.txBytes) }}
          </p>
        </div>
        <div class="border-l border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0 lg:border-t-0">
          <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.blockedConnections') }}</p>
          <p
            class="mt-1 font-mono text-base font-semibold tabular-nums"
            :class="portal.tokenStats.deniedDialsTotal > 0 ? 'text-amber-300' : 'text-slate-300'"
          >
            {{ portal.tokenStats.deniedDialsTotal }}
          </p>
        </div>
      </div>
    </section>

    <!-- MANAGED parent site: select eligible VPN peers -->
    <template v-if="portal.parentVpnMode === 'MANAGED'">
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.attachTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.endpoints.attachDesc') }}
            </p>
          </div>
          <button
            type="button"
            class="hidden h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:inline-flex"
            :disabled="loadingVpn"
            @click="loadParentPeers"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingVpn }" aria-hidden="true" />
            {{ t('siteAdmin.settings.subSite.endpoints.refreshPeers') }}
          </button>
        </div>

        <div
          v-if="vpnLoadError"
          role="alert"
          class="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
        >
          {{ vpnLoadError }}
        </div>

        <div
          v-else-if="vpnLoaded && eligiblePeers.length === 0"
          class="mt-4 rounded-lg border border-slate-800 bg-slate-950/60 p-4 text-xs text-slate-400"
        >
          <p>{{ t('siteAdmin.settings.subSite.endpoints.noEligiblePeers') }}</p>
          <slot name="empty-peers-action" />
        </div>

        <form
          v-else
          class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center"
          @submit.prevent="attachManagedPeer"
        >
          <CustomSelect
            v-model="selectedPeerId"
            :options="unattachedPeerOptions"
            :disabled="loadingVpn || unattachedPeerOptions.length === 0"
            :placeholder="
              loadingVpn
                ? t('siteAdmin.settings.subSite.endpoints.loadingPeers')
                : unattachedPeerOptions.length === 0
                  ? t('siteAdmin.settings.subSite.endpoints.allAttached')
                  : t('siteAdmin.settings.subSite.endpoints.selectPeerPlaceholder')
            "
            :aria-label="t('siteAdmin.settings.subSite.endpoints.selectPeerAria')"
            class="w-full min-w-0 sm:flex-1"
            trigger-class="h-10"
          />
          <button
            type="submit"
            :disabled="savingEndpoints || !selectedPeerId"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg px-4 text-xs font-semibold transition disabled:opacity-50"
            :class="primaryBtnClass"
          >
            <Plus class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('siteAdmin.settings.subSite.endpoints.attachBtn') }}
          </button>
        </form>
      </section>

      <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.attachedListTitle') }}</h2>
          <span class="font-mono text-[11px] tabular-nums text-slate-500">
            {{ t('siteAdmin.settings.subSite.endpoints.attachedCount', { count: portal.endpoints.length }) }}
          </span>
        </div>

        <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
          {{ t('siteAdmin.settings.subSite.endpoints.noAttachedManaged') }}
        </div>

        <div v-else>
          <div class="divide-y divide-slate-800/70 lg:hidden">
            <div
              v-for="ep in portal.endpoints"
              :key="ep.id"
              class="flex items-center justify-between gap-3 p-4 text-xs"
            >
              <div class="min-w-0">
                <p class="truncate font-medium text-white">{{ ep.label }}</p>
                <p class="mt-0.5 font-mono text-[11px] text-slate-400">{{ ep.cidr }}</p>
              </div>
              <button
                type="button"
                :disabled="savingEndpoints"
                class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50 sm:h-8 sm:text-[11px]"
                @click="removeManagedPeer(ep.id, ep.label)"
              >
                {{ t('siteAdmin.settings.subSite.endpoints.detach') }}
              </button>
            </div>
          </div>

          <div class="hidden overflow-x-auto lg:block">
            <table class="w-full text-left text-xs">
              <thead class="border-b border-slate-800 text-slate-400">
                <tr>
                  <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('siteAdmin.settings.subSite.endpoints.colEndpoint') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAllowedIp') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAttached') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('siteAdmin.members.table.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-800/70">
                <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                  <td class="px-4 py-2.5 font-medium text-white sm:px-5">{{ ep.label }}</td>
                  <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                    {{ formatDateTime(ep.createdAt) }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                    <button
                      type="button"
                      :disabled="savingEndpoints"
                      class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                      @click="removeManagedPeer(ep.id, ep.label)"
                    >
                      {{ t('siteAdmin.settings.subSite.endpoints.detach') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>
    </template>

    <!-- EXTERNAL parent site: manual IPv4/CIDR allowlist -->
    <template v-else>
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.addCidrTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.settings.subSite.endpoints.addCidrDesc') }}
        </p>
        <p v-if="portal.parentLanSubnets?.length" class="mt-2 font-mono text-[11px] text-slate-300">
          {{ t('siteAdmin.settings.subSite.endpoints.parentLanSubnets', { subnets: portal.parentLanSubnets.join(', ') }) }}
        </p>

        <form
          novalidate
          class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-start"
          @submit.prevent="addManualCidr"
        >
          <div class="w-full sm:flex-1">
            <label for="subsite-endpoint-new-cidr" class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.endpoints.ipv4OrCidrLabel') }}
            </label>
            <input
              id="subsite-endpoint-new-cidr"
              v-model="newCidr"
              :placeholder="cidrPlaceholder"
              class="h-10 w-full rounded-lg border bg-slate-950 px-3 font-mono text-xs text-white"
              :class="newCidrErr ? 'border-rose-500 focus:border-rose-400' : ['border-slate-700', focusBorderClass]"
            />
            <p v-if="newCidrErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newCidrErr }}</p>
          </div>
          <div class="w-full sm:w-56">
            <label for="subsite-endpoint-new-cidr-label" class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.endpoints.labelOptional') }}
            </label>
            <input
              id="subsite-endpoint-new-cidr-label"
              v-model="newCidrLabel"
              :placeholder="t('siteAdmin.settings.subSite.endpoints.labelPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white"
              :class="focusBorderClass"
            />
          </div>
          <div class="sm:pt-5">
            <button
              type="submit"
              :disabled="savingEndpoints"
              class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg px-4 text-xs font-semibold transition disabled:opacity-50 sm:w-auto"
              :class="primaryBtnClass"
            >
              <Plus class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('siteAdmin.settings.subSite.endpoints.addEndpointBtn') }}
            </button>
          </div>
        </form>
      </section>

      <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.configuredListTitle') }}</h2>
          <span class="font-mono text-[11px] tabular-nums text-slate-500">
            {{ t('siteAdmin.settings.subSite.endpoints.configuredCount', { count: portal.endpoints.length }) }}
          </span>
        </div>

        <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
          {{ t('siteAdmin.settings.subSite.endpoints.noConfiguredManual') }}
        </div>

        <div v-else>
          <div class="divide-y divide-slate-800/70 lg:hidden">
            <div
              v-for="ep in portal.endpoints"
              :key="ep.id"
              class="flex items-center justify-between gap-3 p-4 text-xs"
            >
              <div class="min-w-0">
                <p class="truncate font-medium text-white">{{ ep.label }}</p>
                <p class="mt-0.5 font-mono text-[11px] text-slate-400">{{ ep.cidr }}</p>
              </div>
              <button
                type="button"
                :disabled="savingEndpoints"
                class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50 sm:h-8 sm:text-[11px]"
                @click="removeManualCidr(ep.id, ep.cidr)"
              >
                {{ t('siteAdmin.members.remove') }}
              </button>
            </div>
          </div>

          <div class="hidden overflow-x-auto lg:block">
            <table class="w-full text-left text-xs">
              <thead class="border-b border-slate-800 text-slate-400">
                <tr>
                  <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('siteAdmin.settings.subSite.endpoints.colLabel') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAllowedIp') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAdded') }}</th>
                  <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('siteAdmin.members.table.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-800/70">
                <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                  <td class="px-4 py-2.5 font-medium text-white sm:px-5">{{ ep.label }}</td>
                  <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                    {{ formatDateTime(ep.createdAt) }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                    <button
                      type="button"
                      :disabled="savingEndpoints"
                      class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                      @click="removeManualCidr(ep.id, ep.cidr)"
                    >
                      {{ t('siteAdmin.members.remove') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
