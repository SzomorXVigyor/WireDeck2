<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { WebviewWriteAudit } from '../../../types/webview'
import { decodePrecision, formatPrecisionValue } from '../../../utils/precision'
import { auditRoleBadgeClass, auditRoleLabel, formatUserActor } from '../../../utils/userDisplay'
import ListRow from '../../../components/ListRow.vue'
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
  <section :aria-label="t('siteAdmin.auditLogs.webview.title')">
    <!-- Phone rows -->
    <div class="wd-rows md:hidden">
      <ListRow v-for="entry in auditPag.paginatedItems.value" :key="entry.id" :title="entry.registerName || entry.registerMappingId || '-'">
        <template #meta>
          <span class="truncate" :class="{ italic: isAnonymizedUser(entry) }">{{ formatUser(entry) }}</span>
          <span class="shrink-0 tabular-nums">{{ new Date(entry.createdAt).toLocaleString(localeStore.intlLocale) }}</span>
        </template>
        <template #aside>
          <span class="shrink-0 font-mono text-xs" :class="entry.status === 'OK' ? 'text-slate-100' : 'text-rose-300'">{{ formatWriteValue(entry) }}</span>
        </template>
        <dl class="wd-facts">
          <div>
            <dt>{{ t('siteAdmin.auditLogs.webview.time') }}</dt>
            <dd class="tabular-nums">{{ new Date(entry.createdAt).toLocaleString(localeStore.intlLocale) }}</dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.columns.user') }}</dt>
            <dd class="break-all">
              <span :class="{ italic: isAnonymizedUser(entry) }">{{ formatUser(entry) }}</span>
              <span v-if="auditRoleLabel(entry.userRole, t)" class="ml-2 text-xs" :class="auditRoleBadgeClass(entry.userRole)">{{ auditRoleLabel(entry.userRole, t) }}</span>
            </dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.webview.register') }}</dt>
            <dd>{{ entry.registerName || entry.registerMappingId }}<template v-if="entry.deviceName && !isSubSite"> ({{ entry.deviceName }})</template></dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.webview.value') }}</dt>
            <dd class="font-mono">
              {{ formatWriteValue(entry) }}
              <span v-if="entry.pulseMs && entry.pulseMs > 0" class="ml-2 text-slate-400">{{ t('siteAdmin.auditLogs.webview.pulseBadge', { ms: entry.pulseMs }) }}</span>
            </dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.webview.result') }}</dt>
            <dd>
              <span class="wd-state" :class="entry.status === 'OK' ? 'text-emerald-300' : 'text-rose-300'">
                {{ entry.status === 'OK' ? t('siteAdmin.auditLogs.webview.statusOk') : t('siteAdmin.auditLogs.webview.statusFailed') }}
              </span>
              <p v-if="entry.errorMessage" class="font-mono text-xs text-rose-300">{{ entry.errorMessage }}</p>
            </dd>
          </div>
        </dl>
      </ListRow>
      <p v-if="entries.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
        {{ t('siteAdmin.auditLogs.webview.empty') }}
      </p>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="wd-band">
          <tr>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.webview.time') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.columns.user') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.webview.register') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.webview.value') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.webview.result') }}</th>
          </tr>
        </thead>
        <tbody class="wd-rows">
          <tr v-for="entry in auditPag.paginatedItems.value" :key="entry.id">
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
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
                  class="inline-flex shrink-0 items-center text-xs"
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
                  class="text-xs text-slate-300"
                >
                  {{ t('siteAdmin.auditLogs.webview.pulseBadge', { ms: entry.pulseMs }) }}
                </span>
              </div>
            </td>
            <td class="px-4 py-2.5">
              <div class="flex flex-col gap-0.5">
                <span
                  class="wd-state"
                  :class="
                    entry.status === 'OK'
                      ? 'text-emerald-300'
                      : 'text-rose-300'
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
            <td colspan="5" class="px-4 py-6 text-center text-slate-500">{{ t('siteAdmin.auditLogs.webview.empty') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="auditPag.page.value"
      v-model:page-size="auditPag.pageSize.value"
      :total-items="auditPag.totalItems.value"
    />
    <div v-if="hasMore" class="border-t border-slate-800/80 px-4 py-3 text-center">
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
