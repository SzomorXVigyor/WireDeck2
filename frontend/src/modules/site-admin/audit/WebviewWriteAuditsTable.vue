<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { WebviewWriteAudit } from '../../../types/webview'
import { decodePrecision, formatPrecisionValue } from '../../../utils/precision'
import { auditRoleBadgeClass, auditRoleLabel, formatUserActor } from '../../../utils/userDisplay'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'

const props = withDefaults(
  defineProps<{
    entries: WebviewWriteAudit[]
    isSubSite?: boolean
    usersResolved?: boolean
    hasMore?: boolean
    loadingMore?: boolean
  }>(),
  {
    isSubSite: false,
    usersResolved: true,
    hasMore: false,
    loadingMore: false,
  },
)

const emit = defineEmits<{
  'load-more': []
}>()

const { t } = useI18n()
const localeStore = useLocaleStore()
const auditPag = usePagination(() => props.entries)

function formatUser(entry: WebviewWriteAudit): string {
  return formatUserActor(entry.userEmail, entry.userId, t, props.usersResolved)
}

function isAnonymizedUser(entry: WebviewWriteAudit): boolean {
  return !entry.userEmail
}

function formatWriteValue(entry: WebviewWriteAudit): string {
  const prec = entry.precision ?? 0
  let formatted: string
  if (entry.dataType === 'FLOAT32' && prec === 0) {
    // Preserve fractional FLOAT32 values instead of rounding to integer via toFixed(0).
    formatted = Number.isFinite(entry.value) ? Number(entry.value.toPrecision(7)).toString() : '--'
  } else if (entry.dataType === 'FLOAT32' && prec < 0) {
    const decoded = decodePrecision(entry.value, prec)
    formatted = Number.isFinite(decoded) ? Number(decoded.toPrecision(7)).toString() : '--'
  } else {
    formatted = formatPrecisionValue(entry.value, prec)
  }
  return entry.unit ? `${formatted} ${entry.unit}` : formatted
}
</script>

<template>
  <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
    <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
      <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.auditLogs.webview.title') }}</h2>
    </div>

    <!-- Mobile Cards -->
    <div class="divide-y divide-slate-800/70 md:hidden">
      <div v-for="entry in auditPag.paginatedItems.value" :key="entry.id" class="space-y-1.5 p-4 text-xs">
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <p class="truncate font-medium text-white">{{ entry.registerName || entry.registerMappingId }}</p>
            <p v-if="entry.deviceName && !isSubSite" class="truncate text-[11px] text-slate-400">
              {{ entry.deviceName }}
            </p>
          </div>
          <span
            class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-semibold"
            :class="
              entry.status === 'OK'
                ? 'border border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
                : 'border border-rose-500/30 bg-rose-500/15 text-rose-300'
            "
          >
            {{ entry.status === 'OK' ? t('siteAdmin.auditLogs.webview.statusOk') : t('siteAdmin.auditLogs.webview.statusFailed') }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <span
            class="truncate"
            :class="isAnonymizedUser(entry) ? 'italic text-slate-400' : 'text-slate-300'"
            :title="formatUser(entry)"
          >
            {{ formatUser(entry) }}
          </span>
          <span
            v-if="auditRoleLabel(entry.userRole, t)"
            class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-medium"
            :class="auditRoleBadgeClass(entry.userRole)"
          >
            {{ auditRoleLabel(entry.userRole, t) }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2 font-mono text-[11px] tabular-nums">
          <span class="text-slate-200">{{ t('siteAdmin.auditLogs.webview.valuePrefix', { value: formatWriteValue(entry) }) }}</span>
          <span
            v-if="entry.pulseMs && entry.pulseMs > 0"
            class="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300"
          >
            {{ t('siteAdmin.auditLogs.webview.pulseBadge', { ms: entry.pulseMs }) }}
          </span>
        </div>

        <p class="font-mono text-[11px] tabular-nums text-slate-400">
          {{ new Date(entry.createdAt).toLocaleString(localeStore.intlLocale) }}
        </p>

        <p v-if="entry.errorMessage" class="font-mono text-[11px] text-rose-300/90">
          {{ entry.errorMessage }}
        </p>
      </div>
      <div v-if="entries.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
        {{ t('siteAdmin.auditLogs.webview.empty') }}
      </div>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="border-b border-slate-800 text-slate-400">
          <tr>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.webview.time') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.columns.user') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.webview.register') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.webview.value') }}</th>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.webview.result') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-800/70">
          <tr v-for="entry in auditPag.paginatedItems.value" :key="entry.id" class="hover:bg-slate-800/30">
            <td class="whitespace-nowrap px-5 py-2.5 font-mono tabular-nums text-slate-400">
              {{ new Date(entry.createdAt).toLocaleString(localeStore.intlLocale) }}
            </td>
            <td class="px-4 py-2.5">
              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  class="max-w-[220px] truncate"
                  :class="isAnonymizedUser(entry) ? 'italic text-slate-400' : 'text-slate-200'"
                  :title="formatUser(entry)"
                >
                  {{ formatUser(entry) }}
                </span>
                <span
                  v-if="auditRoleLabel(entry.userRole, t)"
                  class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-medium"
                  :class="auditRoleBadgeClass(entry.userRole)"
                >
                  {{ auditRoleLabel(entry.userRole, t) }}
                </span>
              </div>
            </td>
            <td class="px-4 py-2.5">
              <span class="block max-w-[240px] truncate font-medium text-slate-200" :title="entry.registerName">
                {{ entry.registerName || entry.registerMappingId }}
              </span>
              <p v-if="entry.deviceName && !isSubSite" class="mt-0.5 max-w-[260px] truncate text-[11px] text-slate-500">
                {{ entry.deviceName }}
              </p>
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-200">
              <div class="flex items-center gap-1.5">
                <span>{{ formatWriteValue(entry) }}</span>
                <span
                  v-if="entry.pulseMs && entry.pulseMs > 0"
                  class="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300"
                >
                  {{ t('siteAdmin.auditLogs.webview.pulseBadge', { ms: entry.pulseMs }) }}
                </span>
              </div>
            </td>
            <td class="px-5 py-2.5">
              <div class="flex flex-col gap-0.5">
                <span
                  class="inline-flex w-fit items-center rounded px-1.5 py-0.5 text-[10px] font-semibold"
                  :class="
                    entry.status === 'OK'
                      ? 'border border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
                      : 'border border-rose-500/30 bg-rose-500/15 text-rose-300'
                  "
                >
                  {{ entry.status === 'OK' ? t('siteAdmin.auditLogs.webview.statusOk') : t('siteAdmin.auditLogs.webview.statusFailed') }}
                </span>
                <span v-if="entry.errorMessage" class="max-w-[260px] truncate font-mono text-[11px] text-rose-300/90" :title="entry.errorMessage">
                  {{ entry.errorMessage }}
                </span>
              </div>
            </td>
          </tr>
          <tr v-if="entries.length === 0">
            <td colspan="5" class="px-5 py-6 text-center text-slate-500">{{ t('siteAdmin.auditLogs.webview.empty') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="auditPag.page.value"
      v-model:page-size="auditPag.pageSize.value"
      :total-items="auditPag.totalItems.value"
    />
    <div v-if="hasMore" class="border-t border-slate-800/80 px-4 py-3 text-center sm:px-5">
      <button
        type="button"
        :disabled="loadingMore"
        class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-50"
        @click="emit('load-more')"
      >
        {{ loadingMore ? t('siteAdmin.auditLogs.loadingMore') : t('siteAdmin.auditLogs.loadMore') }}
      </button>
    </div>
  </section>
</template>
