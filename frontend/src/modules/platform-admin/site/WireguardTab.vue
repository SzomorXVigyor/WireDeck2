<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Cpu } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { Site } from '../../../types/iam'
import { copyToClipboard } from '../../../utils/clipboard'
import { shortKey } from '../../../utils/format'
import { validateCidrList } from '../../../utils/validation'
import WireguardConfEditor from '../../../components/WireguardConfEditor.vue'

/** Client config of a site with an external WireGuard server. Managed sites use AdminSiteVpnPanel. */
const props = defineProps<{
  site: Site
}>()

const emit = defineEmits<{
  updated: [site: Site]
  refresh: []
}>()

const { t } = useI18n()
const toast = useToastStore()

const copiedKey = ref<string | null>(null)

const wgConf = ref('')
const wgOverrideSubnets = ref('')
const wgNeedsNarrowing = ref(false)
const wgWarnings = ref<string[]>([])
const rotatingWg = ref(false)

async function rotateSiteConf() {
  if (!wgConf.value.trim() || rotatingWg.value) return
  const subnetErr =
    wgNeedsNarrowing.value && !wgOverrideSubnets.value.trim()
      ? t('platformAdmin.sites.validation.narrowingRequired')
      : validateCidrList(wgOverrideSubnets.value, t('platformAdmin.sites.validation.lanSubnetsField'))
  if (subnetErr) {
    toast.error(subnetErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  rotatingWg.value = true
  wgWarnings.value = []
  try {
    const overrides = wgOverrideSubnets.value
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await apiRequest<{ site: Site; warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${props.site.id}/conf`,
      {
        method: 'POST',
        body: JSON.stringify({
          wireguardConf: wgConf.value,
          ...(overrides.length ? { overrideAllowedIPs: overrides } : {}),
        }),
      },
    )
    emit('updated', res.site)
    wgWarnings.value = res.warnings || []
    wgConf.value = ''
    wgOverrideSubnets.value = ''
    wgNeedsNarrowing.value = false
    toast.success(t('platformAdmin.siteDetail.toast.wgRotated'))
    emit('refresh')
  } catch (err) {
    if (err instanceof ApiError && err.isCatchAllAllowedIPs()) {
      wgNeedsNarrowing.value = true
      toast.warning(
        t('platformAdmin.siteDetail.toast.wgNarrowingMsg'),
        t('platformAdmin.sites.toast.narrowingTitle'),
      )
    } else {
      toast.error(err, t('platformAdmin.siteDetail.toast.wgRotateFailed'))
    }
  } finally {
    rotatingWg.value = false
  }
}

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
</script>

<template>
  <div class="space-y-5">
    <section v-if="site.wireguard" class="wd-panel p-4 sm:p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.wireguard.metadataTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.siteDetail.wireguard.metadataSubtitle') }}
          </p>
        </div>
        <RouterLink
          :to="`/admin/runners/${site.id}`"
          class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-8"
        >
          <Cpu class="h-3.5 w-3.5 text-indigo-400" aria-hidden="true" />
          {{ t('platformAdmin.siteDetail.wireguard.inspectTraffic') }}
        </RouterLink>
      </div>
      <dl class="grid gap-x-6 gap-y-4 text-xs sm:grid-cols-2 lg:grid-cols-3">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.remoteEndpoint') }}</dt>
          <dd class="mt-1 break-all font-mono text-slate-200">
            {{ site.wireguard.endpointHost }}:{{ site.wireguard.endpointPort }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.allowedLanSubnets') }}</dt>
          <dd class="mt-1 break-words font-mono text-slate-200">
            {{ site.wireguard.lanSubnets.join(', ') }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.mtuKeepalive') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">
            {{ site.wireguard.mtu || 1420 }} / {{ site.wireguard.persistentKeepalive }}s
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.peerPublicKey') }}</dt>
          <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
            <span class="truncate" :title="site.wireguard.publicKey">{{ site.wireguard.publicKey }}</span>
            <button
              type="button"
              :title="t('platformAdmin.siteDetail.wireguard.peerPublicKey')"
              :aria-label="t('platformAdmin.siteDetail.wireguard.peerPublicKey')"
              class="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-7 sm:w-7"
              @click="copyText(site.wireguard.publicKey)"
            >
              <Check v-if="copiedKey === site.wireguard.publicKey" class="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.clientPublicKey') }}</dt>
          <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
            <span class="truncate" :title="site.wireguard.clientPublicKey">{{ site.wireguard.clientPublicKey }}</span>
            <button
              type="button"
              :title="t('platformAdmin.siteDetail.wireguard.clientPublicKey')"
              :aria-label="t('platformAdmin.siteDetail.wireguard.clientPublicKey')"
              class="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-7 sm:w-7"
              @click="copyText(site.wireguard.clientPublicKey)"
            >
              <Check v-if="copiedKey === site.wireguard.clientPublicKey" class="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
              <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.configFingerprint') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200" :title="site.wireguard.confFingerprint">
            {{ shortKey(site.wireguard.confFingerprint, 16, 8) }}
          </dd>
        </div>
      </dl>
    </section>

    <section class="wd-panel p-4 sm:p-5">
      <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.wireguard.rotateTitle') }}</h2>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('platformAdmin.siteDetail.wireguard.rotateSubtitle') }}
      </p>
      <form class="mt-4 space-y-3" @submit.prevent="rotateSiteConf">
        <WireguardConfEditor
          v-model="wgConf"
          v-model:override-subnets="wgOverrideSubnets"
          :needs-narrowing="wgNeedsNarrowing"
          :warnings="wgWarnings"
        />
        <button
          type="submit"
          :disabled="rotatingWg || !wgConf.trim()"
          class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
        >
          {{ rotatingWg ? t('platformAdmin.siteDetail.wireguard.rotating') : t('platformAdmin.siteDetail.wireguard.rotateAction') }}
        </button>
      </form>
    </section>
  </div>
</template>
