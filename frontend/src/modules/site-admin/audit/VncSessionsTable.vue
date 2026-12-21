<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { VncSession } from '../../../types/vnc'
import { formatBytes } from '../../../utils/format'
import { auditRoleBadgeClass, auditRoleLabel, formatUserActor } from '../../../utils/userDisplay'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'

const props = withDefaults(
  defineProps<{
    sessions: VncSession[]
    usersResolved?: boolean
    hasMore?: boolean
    loadingMore?: boolean
  }>(),
  {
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
const sessionPag = usePagination(() => props.sessions)

function formatUser(s: VncSession): string {
  return formatUserActor(s.userEmail, s.userId, t, props.usersResolved)
}

function isAnonymizedUser(s: VncSession): boolean {
  return !s.userEmail
}
</script>

<template>
  <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
    <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
      <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.auditLogs.vnc.title') }}</h2>
    </div>

    <!-- Mobile Cards -->
    <div class="divide-y divide-slate-800/70 md:hidden">
      <div v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="space-y-1.5 p-4 text-xs">
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <p class="truncate font-medium text-white">{{ s.targetName || s.targetId }}</p>
            <div class="mt-0.5 flex flex-wrap items-center gap-1.5">
              <span
                class="truncate"
                :class="isAnonymizedUser(s) ? 'italic text-slate-400' : 'text-slate-300'"
                :title="formatUser(s)"
              >
                {{ formatUser(s) }}
              </span>
              <span
                v-if="auditRoleLabel(s.userRole, t)"
                class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-medium"
                :class="auditRoleBadgeClass(s.userRole)"
              >
                {{ auditRoleLabel(s.userRole, t) }}
              </span>
            </div>
          </div>
          <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-300">
            {{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}
          </span>
        </div>
        <p class="font-mono text-[11px] tabular-nums text-slate-400">
          {{ t('siteAdmin.auditLogs.vnc.startedPrefix', { time: new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }) }}
        </p>
        <p class="font-mono text-[11px] tabular-nums text-slate-400">
          {{
            t('siteAdmin.auditLogs.vnc.endedPrefix', {
              time: s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.auditLogs.vnc.open'),
            })
          }}
        </p>
        <p v-if="s.closeReason" class="font-mono text-[11px] text-slate-500">
          {{ t('siteAdmin.auditLogs.vnc.reasonPrefix', { reason: s.closeReason }) }}
        </p>
      </div>
      <div v-if="sessions.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
        {{ t('siteAdmin.auditLogs.vnc.empty') }}
      </div>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="border-b border-slate-800 text-slate-400">
          <tr>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.columns.user') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.vnc.target') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.vnc.started') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.vnc.ended') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.vnc.traffic') }}</th>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.auditLogs.vnc.closeReason') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-800/70">
          <tr v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="hover:bg-slate-800/30">
            <td class="px-5 py-2.5">
              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  class="max-w-[220px] truncate"
                  :class="isAnonymizedUser(s) ? 'italic text-slate-400' : 'text-slate-200'"
                  :title="formatUser(s)"
                >
                  {{ formatUser(s) }}
                </span>
                <span
                  v-if="auditRoleLabel(s.userRole, t)"
                  class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-medium"
                  :class="auditRoleBadgeClass(s.userRole)"
                >
                  {{ auditRoleLabel(s.userRole, t) }}
                </span>
              </div>
            </td>
            <td class="px-4 py-2.5 text-slate-200">
              <span class="block max-w-[240px] truncate" :title="s.targetName || s.targetId || ''">{{ s.targetName || s.targetId }}</span>
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
              {{ new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }}
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
              <span
                v-if="!s.endedAt"
                class="inline-flex items-center rounded border border-emerald-500/30 bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-300"
              >
                {{ t('siteAdmin.auditLogs.vnc.open') }}
              </span>
              <span v-else>{{ new Date(s.endedAt).toLocaleString(localeStore.intlLocale) }}</span>
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-300">
              {{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}
            </td>
            <td class="px-5 py-2.5 font-mono text-slate-400">{{ s.closeReason || '-' }}</td>
          </tr>
          <tr v-if="sessions.length === 0">
            <td colspan="6" class="px-5 py-6 text-center text-slate-500">{{ t('siteAdmin.auditLogs.vnc.empty') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="sessionPag.page.value"
      v-model:page-size="sessionPag.pageSize.value"
      :total-items="sessionPag.totalItems.value"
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
