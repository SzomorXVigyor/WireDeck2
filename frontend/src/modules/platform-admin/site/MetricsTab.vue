<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { Site, SiteRuntimeMetricsResponse } from '../../../types/iam'
import type { AlarmSummary } from '../../../types/webview'
import {
  formatBytes,
  formatDateTime,
  formatDurationSeconds,
  formatElapsedSince,
  shortKey,
} from '../../../utils/format'
import ListRow from '../../../components/ListRow.vue'

const props = defineProps<{
  site: Site
  data: SiteRuntimeMetricsResponse | null
  alarmSummary: AlarmSummary
}>()

const { t } = useI18n()
const localeStore = useLocaleStore()

const webview = computed(() => props.data?.webview ?? null)
const webviewSessions = computed(() => webview.value?.sessions ?? [])
const devices = computed(() => webview.value?.devices ?? [])
const healthyDeviceCount = computed(() => devices.value.filter((d) => d.healthy).length)
const failingDeviceCount = computed(() => devices.value.filter((d) => !d.healthy).length)
const vncSessions = computed(() => props.data?.vncActiveSessions ?? [])
const vncCombinedBytes = computed(() =>
  vncSessions.value.reduce((acc, s) => acc + (s.bytesIn || 0) + (s.bytesOut || 0), 0),
)
const totalSessions = computed(() => (webview.value?.activeWsClients ?? 0) + vncSessions.value.length)
const cache = computed(() => props.data?.cache ?? null)
const tsdb = computed(() => props.data?.tsdb ?? null)
const tsdbAggBytes = computed(() =>
  tsdb.value ? tsdb.value.estimatedAgg1mBytes + tsdb.value.estimatedAgg1hBytes : 0,
)
const pendingAlarmsCount = computed(() => props.data?.pendingAlarms?.length ?? 0)

const nowMs = ref(Date.now())
let clockTimer: number | null = null

watch(
  () => props.data,
  () => {
    nowMs.value = Date.now()
  },
)

onMounted(() => {
  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
    clockTimer = null
  }
})
</script>

<template>
  <div class="space-y-5 sm:space-y-6">
    <!-- Application-Level Summary Strip (2-col mobile, 3-col sm/lg, 5-col xl+) -->
    <section class="wd-list">
      <div class="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-5 xl:divide-x xl:divide-slate-800/80">
        <div class="p-3.5 sm:p-4">
          <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.activeSessions') }}</p>
          <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
            {{ totalSessions }}
          </p>
          <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
            {{ webview?.activeWsClients ?? 0 }} WebView | {{ vncSessions.length }} VNC
          </p>
        </div>

        <div class="border-l border-slate-800/80 p-3.5 sm:p-4 xl:border-l-0">
          <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.valkeyCache') }}</p>
          <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
            {{ cache ? cache.webviewSampleCount : 0 }}
            <span class="text-xs font-normal text-slate-500">{{ t('platformAdmin.siteDetail.metrics.samplesUnit') }}</span>
          </p>
          <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.authzEntries', { count: cache ? cache.authzCacheEntries : 0 }) }}
          </p>
        </div>

        <div class="border-t border-slate-800/80 p-3.5 sm:border-l sm:border-t-0 sm:p-4 xl:border-l-0">
          <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.webviewDevices') }}</p>
          <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
            {{ healthyDeviceCount }}
            <span class="text-xs font-normal text-slate-500">/ {{ devices.length }}</span>
          </p>
          <p
            class="mt-0.5 truncate font-mono text-[11px]"
            :class="failingDeviceCount > 0 ? 'text-amber-300' : 'text-slate-500'"
          >
            {{
              failingDeviceCount > 0
                ? t('platformAdmin.siteDetail.metrics.backingOff', { count: failingDeviceCount })
                : t('platformAdmin.siteDetail.metrics.allHealthy')
            }}
          </p>
        </div>

        <div class="border-l border-t border-slate-800/80 p-3.5 sm:border-l-0 sm:p-4 xl:border-t-0">
          <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.vncSessions') }}</p>
          <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
            {{ vncSessions.length }}
          </p>
          <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
            {{ vncSessions.length > 0 ? formatBytes(vncCombinedBytes) : t('platformAdmin.siteDetail.metrics.noLiveTraffic') }}
          </p>
        </div>

        <div class="col-span-2 border-t border-slate-800/80 p-3.5 sm:border-l sm:p-4 xl:col-span-1 xl:border-l-0 xl:border-t-0">
          <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.alarms') }}</p>
          <p
            class="mt-1.5 font-mono text-base font-semibold tabular-nums sm:text-lg"
            :class="alarmSummary.activeCount > 0 ? 'text-rose-300' : pendingAlarmsCount > 0 ? 'text-amber-300' : 'text-white'"
          >
            {{ alarmSummary.activeCount }}
            <span class="text-xs font-normal text-slate-500">{{ t('platformAdmin.siteDetail.metrics.activeUnit') }}</span>
          </p>
          <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
            <template v-if="alarmSummary.activeCritical > 0 || alarmSummary.activeWarning > 0">
              {{
                t('platformAdmin.siteDetail.metrics.alarmSummaryCritWarn', {
                  crit: alarmSummary.activeCritical,
                  warn: alarmSummary.activeWarning,
                  hold: pendingAlarmsCount,
                })
              }}
            </template>
            <template v-else>
              {{
                t('platformAdmin.siteDetail.metrics.alarmSummaryPending', {
                  hold: pendingAlarmsCount,
                  unacked: alarmSummary.unacknowledgedCount,
                })
              }}
            </template>
          </p>
        </div>
      </div>
    </section>

    <!-- Aggregated Valkey Cache State -->
    <section v-if="cache" class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">
          {{ t('platformAdmin.siteDetail.metrics.valkeyStateTitle') }}
        </h2>
        <span v-if="data?.collectedAt" class="hidden font-mono text-[11px] tabular-nums text-slate-500 sm:inline">
          {{ t('platformAdmin.siteDetail.metrics.snapshotAt', { time: formatDateTime(data.collectedAt) }) }}
        </span>
      </div>
      <dl class="grid grid-cols-2 text-xs xl:grid-cols-4 xl:divide-x xl:divide-slate-800/70">
        <div class="p-3.5 sm:p-4">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.warmRegisterSamples') }}</dt>
          <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
            {{ cache.webviewSampleCount }}
          </dd>
        </div>
        <div class="border-l border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.sampleQuality') }}</dt>
          <dd class="mt-1.5 flex flex-wrap items-center gap-1 font-mono text-[10px] tabular-nums sm:text-[11px]">
            <span class="text-emerald-300 text-xs">GOOD {{ cache.goodSamples }}</span>
            <span class="text-amber-300 text-xs">STALE {{ cache.staleSamples }}</span>
            <span class="text-rose-300 text-xs">BAD {{ cache.badSamples }}</span>
          </dd>
        </div>
        <div class="border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-t-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.sampleCacheTtl') }}</dt>
          <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
            {{
              cache.sampleCacheTtlSeconds > 0
                ? formatDurationSeconds(cache.sampleCacheTtlSeconds)
                : t('platformAdmin.siteDetail.metrics.empty')
            }}
          </dd>
        </div>
        <div class="border-l border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0 xl:border-t-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.cachedAuthzEntries') }}</dt>
          <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
            {{ cache.authzCacheEntries }}
          </dd>
        </div>
      </dl>
    </section>

    <!-- Time-Series Database Usage (TimescaleDB) -->
    <section v-if="tsdb" class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">
          {{ t('platformAdmin.siteDetail.metrics.tsdbTitle') }}
        </h2>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">
          <template v-if="tsdb.available">
            {{
              t('platformAdmin.siteDetail.metrics.tsdbSeriesCount', {
                active: tsdb.activeSeries,
                configured: tsdb.configuredSeries,
              })
            }}
          </template>
          <template v-else>
            {{ t('platformAdmin.siteDetail.metrics.unavailable') }}
          </template>
        </span>
      </div>

      <div v-if="!tsdb.available" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.tsdbUnavailableDesc') }}
      </div>

      <dl v-else class="grid grid-cols-2 text-xs xl:grid-cols-4 xl:divide-x xl:divide-slate-800/70">
        <div class="p-3.5 sm:p-4">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.estimatedStorage') }}</dt>
          <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
            {{ formatBytes(tsdb.estimatedTotalBytes) }}
          </dd>
          <p class="mt-1 hidden font-mono text-[11px] tabular-nums text-slate-500 sm:block">
            {{
              t('platformAdmin.siteDetail.metrics.rawAndAggBytes', {
                raw: formatBytes(tsdb.estimatedRawBytes),
                agg: formatBytes(tsdbAggBytes),
              })
            }}
          </p>
        </div>

        <div class="border-l border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.rawSamples30d') }}</dt>
          <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
            {{ tsdb.rawSamples.toLocaleString(localeStore.intlLocale) }}
          </dd>
          <p class="mt-1 font-mono text-[11px] tabular-nums text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.estBytes', { bytes: formatBytes(tsdb.estimatedRawBytes) }) }}
          </p>
        </div>

        <div class="border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-t-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.aggregates1y') }}</dt>
          <dd class="mt-1 font-mono text-xs font-semibold tabular-nums text-slate-100 sm:text-sm">
            {{ tsdb.agg1mBuckets.toLocaleString(localeStore.intlLocale) }}
            <span class="text-[11px] font-normal text-slate-500">1m</span>
            |
            {{ tsdb.agg1hBuckets.toLocaleString(localeStore.intlLocale) }}
            <span class="text-[11px] font-normal text-slate-500">1h</span>
          </dd>
          <p class="mt-1 font-mono text-[11px] tabular-nums text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.estBytes', { bytes: formatBytes(tsdbAggBytes) }) }}
          </p>
        </div>

        <div class="border-l border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0 xl:border-t-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.archivedSpan') }}</dt>
          <template v-if="tsdb.oldestSampleAt && tsdb.newestSampleAt">
            <dd class="mt-1 font-mono text-[11px] tabular-nums text-slate-200">
              {{ formatDateTime(tsdb.oldestSampleAt) }}
            </dd>
            <p class="mt-0.5 font-mono text-[11px] tabular-nums text-slate-400">
              {{ t('platformAdmin.siteDetail.metrics.toDateTime', { time: formatDateTime(tsdb.newestSampleAt) }) }}
            </p>
          </template>
          <dd v-else class="mt-1 font-mono text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.noArchivedSamples') }}
          </dd>
        </div>
      </dl>
    </section>

    <!-- Live WebView Sessions -->
    <section class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">
          {{ t('platformAdmin.siteDetail.metrics.webviewSessionsTitle') }}
        </h2>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">
          {{ t('platformAdmin.siteDetail.metrics.clientsCount', { count: webview?.activeWsClients ?? 0 }) }}<span class="hidden sm:inline"> | {{ t('platformAdmin.siteDetail.metrics.subscribedRegistersCount', { count: webview?.subscribedMappings ?? 0 }) }}</span>
        </span>
      </div>

      <div v-if="!site.webviewEnabled && webviewSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.webviewNotEnabled') }}
      </div>

      <div v-else-if="webviewSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.noWebviewClients') }}
      </div>

      <div v-else>
        <div class="wd-rows lg:hidden">
          <ListRow v-for="ws in webviewSessions" :key="ws.clientId" :title="ws.userEmail || shortKey(ws.userId, 8, 4)">
            <template #meta>
              <span>{{ t('platformAdmin.siteDetail.metrics.regsShort', { count: ws.subscribedCount }) }}</span>
            </template>
            <template #aside>
              <span class="shrink-0 font-mono text-xs tabular-nums text-slate-300">{{ formatElapsedSince(ws.connectedAt, nowMs) }}</span>
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colClientId') }}</dt>
                <dd class="break-all font-mono text-xs">{{ ws.clientId }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colSubscribedRegs') }}</dt>
                <dd class="font-mono tabular-nums">{{ ws.subscribedCount }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colPollInterval') }}</dt>
                <dd class="font-mono tabular-nums">{{ ws.pollIntervalMs > 0 ? `${ws.pollIntervalMs} ms` : '-' }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colConnected') }}</dt>
                <dd class="font-mono tabular-nums">{{ formatElapsedSince(ws.connectedAt, nowMs) }}</dd>
              </div>
            </dl>
          </ListRow>
        </div>
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colUser') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colClientId') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colSubscribedRegs') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colPollInterval') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colConnected') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="ws in webviewSessions" :key="ws.clientId">
                <td class="max-w-[240px] px-4 py-2.5 font-mono text-slate-100">
                  <span class="block truncate">{{ ws.userEmail || shortKey(ws.userId, 8, 4) }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-400" :title="ws.clientId">
                  {{ shortKey(ws.clientId, 8, 4) }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                  {{ ws.subscribedCount }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">
                  {{ ws.pollIntervalMs > 0 ? `${ws.pollIntervalMs} ms` : '-' }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">
                  {{ formatElapsedSince(ws.connectedAt, nowMs) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- Live VNC Sessions -->
    <section class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">
          {{ t('platformAdmin.siteDetail.metrics.vncSessionsTitle') }}
        </h2>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">
          {{ t('platformAdmin.siteDetail.metrics.activeCount', { count: vncSessions.length }) }}
        </span>
      </div>

      <div v-if="!site.vncEnabled && vncSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.vncNotEnabled') }}
      </div>

      <div v-else-if="vncSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.noVncSessions') }}
      </div>

      <div v-else>
        <div class="wd-rows xl:hidden">
          <ListRow v-for="sess in vncSessions" :key="sess.sessionId" :title="sess.targetName">
            <template #meta>
              <span class="truncate">{{ sess.userEmail || shortKey(sess.userId, 8, 4) }}</span>
            </template>
            <template #aside>
              <span class="shrink-0 font-mono text-xs tabular-nums text-slate-300">{{ formatElapsedSince(sess.startedAt, nowMs) }}</span>
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colUser') }}</dt>
                <dd class="break-all">{{ sess.userEmail || shortKey(sess.userId, 8, 4) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colDuration') }}</dt>
                <dd class="font-mono tabular-nums">{{ formatElapsedSince(sess.startedAt, nowMs) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colBrowserToTarget') }}</dt>
                <dd class="font-mono tabular-nums">{{ formatBytes(sess.bytesIn) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colTargetToBrowser') }}</dt>
                <dd class="font-mono tabular-nums">{{ formatBytes(sess.bytesOut) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colLastActivity') }}</dt>
                <dd class="font-mono tabular-nums">{{ t('platformAdmin.vpnPanel.agoDuration', { duration: formatElapsedSince(sess.lastActivityAt, nowMs) }) }}</dd>
              </div>
            </dl>
          </ListRow>
        </div>
        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colTarget') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colUser') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colDuration') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colBrowserToTarget') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colTargetToBrowser') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colLastActivity') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="sess in vncSessions" :key="sess.sessionId">
                <td class="px-4 py-2.5">
                  <p class="font-medium text-slate-100">{{ sess.targetName }}</p>
                  <p class="font-mono text-[10px] text-slate-500">{{ shortKey(sess.sessionId, 8, 4) }}</p>
                </td>
                <td class="max-w-[220px] px-4 py-2.5 font-mono text-slate-200">
                  <span class="block truncate">{{ sess.userEmail || shortKey(sess.userId, 8, 4) }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                  {{ formatElapsedSince(sess.startedAt, nowMs) }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-sky-300">
                  {{ formatBytes(sess.bytesIn) }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-emerald-300">
                  {{ formatBytes(sess.bytesOut) }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                  {{ t('platformAdmin.vpnPanel.agoDuration', { duration: formatElapsedSince(sess.lastActivityAt, nowMs) }) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- WebView Devices -->
    <section class="wd-list">
      <div class="wd-toolbar">
        <h2 class="text-sm font-semibold text-white">
          {{ t('platformAdmin.siteDetail.metrics.webviewDevices') }}
        </h2>
        <span v-if="webview?.updatedAt" class="hidden font-mono text-[11px] tabular-nums text-slate-500 sm:inline">
          {{ t('platformAdmin.siteDetail.metrics.updatedAt', { time: formatDateTime(webview.updatedAt) }) }}
        </span>
      </div>

      <div v-if="!site.webviewEnabled && devices.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.webviewNotEnabled') }}
      </div>

      <div v-else-if="devices.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        {{ t('platformAdmin.siteDetail.metrics.noDevicesReported') }}
      </div>

      <div v-else>
        <div class="wd-rows xl:hidden">
          <ListRow v-for="dev in devices" :key="dev.deviceId" :title="dev.name">
            <template #meta>
              <span>{{ dev.inFlight ? t('platformAdmin.siteDetail.metrics.polling') : t('platformAdmin.siteDetail.metrics.idle') }}</span>
              <span v-if="dev.lastPolledAt" class="truncate tabular-nums">{{ t('platformAdmin.vpnPanel.agoDuration', { duration: formatElapsedSince(dev.lastPolledAt, nowMs) }) }}</span>
            </template>
            <template #aside>
              <span class="wd-state shrink-0" :class="dev.healthy ? 'text-emerald-300' : 'text-amber-300'">
                {{ dev.healthy ? t('platformAdmin.siteDetail.metrics.healthyBadge') : t('platformAdmin.siteDetail.metrics.backoffBadge', { count: dev.failures }) }}
              </span>
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colPollActivity') }}</dt>
                <dd>{{ dev.inFlight ? t('platformAdmin.siteDetail.metrics.polling') : t('platformAdmin.siteDetail.metrics.idle') }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colFailures') }}</dt>
                <dd class="font-mono tabular-nums">{{ dev.failures }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colLastPolled') }}</dt>
                <dd class="tabular-nums">{{ dev.lastPolledAt ? formatDateTime(dev.lastPolledAt) : '-' }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.siteDetail.metrics.colNextRetry') }}</dt>
                <dd class="tabular-nums">{{ dev.nextRetryAt ? formatDateTime(dev.nextRetryAt) : '-' }}</dd>
              </div>
            </dl>
          </ListRow>
        </div>

        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colDevice') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colHealth') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.siteDetail.metrics.colPollActivity') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colFailures') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colLastPolled') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colNextRetry') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="dev in devices" :key="dev.deviceId">
                <td class="px-4 py-2.5">
                  <p class="font-medium text-slate-100">{{ dev.name }}</p>
                  <p class="font-mono text-[10px] text-slate-500">{{ dev.deviceId }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5">
                  <span
                    class="wd-state"
                    :class="
                      dev.healthy
                        ? 'text-emerald-300'
                        : 'text-amber-300'
                    "
                  >
                    {{
                      dev.healthy
                        ? t('platformAdmin.siteDetail.metrics.healthyBadge')
                        : t('platformAdmin.siteDetail.metrics.backingOffBadge')
                    }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-300">
                  {{ dev.inFlight ? t('platformAdmin.siteDetail.metrics.polling') : t('platformAdmin.siteDetail.metrics.idle') }}
                </td>
                <td
                  class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums"
                  :class="dev.failures > 0 ? 'text-amber-300' : 'text-slate-400'"
                >
                  {{ dev.failures }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">
                  {{ dev.lastPolledAt ? formatDateTime(dev.lastPolledAt) : '-' }}
                </td>
                <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                  {{ dev.nextRetryAt ? formatDateTime(dev.nextRetryAt) : '-' }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>
  </div>
</template>
