<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Activity, ShieldCheck } from 'lucide-vue-next'
import { useSiteStore } from '../../stores/sites'
import { useLocaleStore } from '../../stores/locale'
import StatusBadge from '../../components/StatusBadge.vue'

const route = useRoute()
const siteStore = useSiteStore()
const localeStore = useLocaleStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const showSkeleton = computed(() => !site.value && (!siteStore.loaded || siteStore.loading))

onMounted(() => {
  void siteStore.fetchSites()
})
</script>

<template>
  <div v-if="showSkeleton" aria-busy="true" class="w-full space-y-5 sm:space-y-6">
    <div class="space-y-2">
      <div class="h-6 w-48 animate-pulse rounded bg-slate-800" />
      <div class="h-3.5 w-72 max-w-full animate-pulse rounded bg-slate-800/70" />
    </div>
    <div class="h-40 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
  </div>

  <div v-else-if="site" class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.tunnel.title') }}</h1>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('siteAdmin.tunnel.subtitle') }}
      </p>
    </div>

    <!-- Tunnel Status & Handshake Telemetry -->
    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-sm font-semibold text-white">
          <Activity class="h-4 w-4 text-amber-400" aria-hidden="true" />
          {{ t('siteAdmin.tunnel.statusTitle') }}
        </div>
        <div class="flex items-center gap-2">
          <StatusBadge :status="site.status" size="sm" />
          <span
            class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
          >
            {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
          </span>
        </div>
      </div>

      <dl class="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 sm:gap-4 lg:grid-cols-4">
        <div class="min-w-0">
          <dt class="text-slate-500">
            {{ site.scopeType === 'PORTAL' ? t('siteAdmin.tunnel.parentSite') : t('siteAdmin.tunnel.siteSlug') }}
          </dt>
          <dd
            class="mt-1 truncate font-mono text-slate-200"
            :title="site.scopeType === 'PORTAL' ? (site.parentSiteName || site.parentSiteId || '-') : (site.slug || '-')"
          >
            {{ site.scopeType === 'PORTAL' ? (site.parentSiteName || site.parentSiteId || '-') : (site.slug || '-') }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteRole') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.role }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.handshakeState') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.handshakeState }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.lastHandshake') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">
            {{ site.lastHandshakeAt ? new Date(site.lastHandshakeAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.tunnel.never') }}
          </dd>
        </div>
      </dl>
    </section>

    <!-- Sub-site attached endpoint allowlist -->
    <section
      v-if="site.scopeType === 'PORTAL'"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5"
    >
      <div class="mb-3 flex items-center gap-2 text-sm font-semibold text-white">
        <ShieldCheck class="h-4 w-4 text-amber-400" aria-hidden="true" />
        {{ t('siteAdmin.tunnel.attachedVpnEndpoints') }}
      </div>
      <div v-if="site.lanSubnets?.length" class="flex flex-wrap gap-2">
        <span
          v-for="cidr in site.lanSubnets"
          :key="cidr"
          class="rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1 font-mono text-xs text-slate-200"
        >
          {{ cidr }}
        </span>
      </div>
      <p v-else class="text-xs text-slate-400">
        {{ t('siteAdmin.tunnel.noAttachedVpnEndpoints') }}
      </p>
    </section>

    <!-- WireGuard Metadata (Non-Secret, populated by API for Platform Admins) -->
    <section v-if="site.wireguard" class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="mb-4 flex items-center gap-2 text-sm font-semibold text-white">
        <ShieldCheck class="h-4 w-4 text-sky-400" aria-hidden="true" />
        {{ t('siteAdmin.tunnel.wireguardMetadataTitle') }}
      </div>
      <dl class="grid gap-4 text-xs sm:grid-cols-2">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.remoteEndpoint') }}</dt>
          <dd class="mt-1 break-all font-mono text-slate-200">
            {{ site.wireguard.endpointHost }}:{{ site.wireguard.endpointPort }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.allowedLanSubnets') }}</dt>
          <dd class="mt-1 break-words font-mono text-slate-200">{{ site.wireguard.lanSubnets.join(', ') }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.peerPublicKey') }}</dt>
          <dd class="mt-1 break-all font-mono text-slate-200" :title="site.wireguard.publicKey">
            {{ site.wireguard.publicKey }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.platformClientPublicKey') }}</dt>
          <dd class="mt-1 break-all font-mono text-slate-200" :title="site.wireguard.clientPublicKey">
            {{ site.wireguard.clientPublicKey }}
          </dd>
        </div>
      </dl>
    </section>
  </div>
</template>
