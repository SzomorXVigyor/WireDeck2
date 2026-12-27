<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { VncSession } from '../../../types/vnc'
import { formatBytes } from '../../../utils/format'
import { auditRoleBadgeClass, auditRoleLabel, formatUserActor } from '../../../utils/userDisplay'
import ListRow from '../../../components/ListRow.vue'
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
  <section :aria-label="t('siteAdmin.auditLogs.vnc.title')">
    <!-- Phone rows -->
    <div class="wd-rows md:hidden">
      <ListRow v-for="s in sessionPag.paginatedItems.value" :key="s.id" :title="s.targetName || s.targetId || '-'">
        <template #meta>
          <span class="truncate" :class="{ italic: isAnonymizedUser(s) }">{{ formatUser(s) }}</span>
          <span class="shrink-0 tabular-nums">{{ new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }}</span>
        </template>
        <template #aside>
          <span v-if="!s.endedAt" class="wd-state shrink-0 text-emerald-300">{{ t('siteAdmin.auditLogs.vnc.open') }}</span>
        </template>
        <dl class="wd-facts">
          <div>
            <dt>{{ t('siteAdmin.auditLogs.columns.user') }}</dt>
            <dd class="break-all">
              <span :class="{ italic: isAnonymizedUser(s) }">{{ formatUser(s) }}</span>
              <span v-if="auditRoleLabel(s.userRole, t)" class="ml-2 text-xs" :class="auditRoleBadgeClass(s.userRole)">{{ auditRoleLabel(s.userRole, t) }}</span>
            </dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.vnc.started') }}</dt>
            <dd class="tabular-nums">{{ new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }}</dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.vnc.ended') }}</dt>
            <dd class="tabular-nums">{{ s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.auditLogs.vnc.open') }}</dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.vnc.traffic') }}</dt>
            <dd class="font-mono tabular-nums">{{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}</dd>
          </div>
          <div>
            <dt>{{ t('siteAdmin.auditLogs.vnc.closeReason') }}</dt>
            <dd class="break-words font-mono text-xs">{{ s.closeReason || '-' }}</dd>
          </div>
        </dl>
      </ListRow>
      <p v-if="sessions.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
        {{ t('siteAdmin.auditLogs.vnc.empty') }}
      </p>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="wd-band">
          <tr>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.columns.user') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.vnc.target') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.vnc.started') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.vnc.ended') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.vnc.traffic') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.auditLogs.vnc.closeReason') }}</th>
          </tr>
        </thead>
        <tbody class="wd-rows">
          <tr v-for="s in sessionPag.paginatedItems.value" :key="s.id">
            <td class="px-4 py-2.5">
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
                  class="inline-flex shrink-0 items-center text-xs"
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
                class="wd-state font-sans text-emerald-300"
              >
                {{ t('siteAdmin.auditLogs.vnc.open') }}
              </span>
              <span v-else>{{ new Date(s.endedAt).toLocaleString(localeStore.intlLocale) }}</span>
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-300">
              {{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}
            </td>
            <td class="px-4 py-2.5 font-mono text-slate-400">{{ s.closeReason || '-' }}</td>
          </tr>
          <tr v-if="sessions.length === 0">
            <td colspan="6" class="px-4 py-6 text-center text-slate-500">{{ t('siteAdmin.auditLogs.vnc.empty') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="sessionPag.page.value"
      v-model:page-size="sessionPag.pageSize.value"
      :total-items="sessionPag.totalItems.value"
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
