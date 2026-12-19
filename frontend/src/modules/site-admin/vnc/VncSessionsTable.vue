<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useLocaleStore } from '../../../stores/locale'
import type { VncSession } from '../../../types/vnc'
import { formatBytes } from '../../../utils/format'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'

const props = defineProps<{
  sessions: VncSession[]
}>()

const { t } = useI18n()
const localeStore = useLocaleStore()
const sessionPag = usePagination(() => props.sessions)
</script>

<template>
  <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
    <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
      <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.vncTargets.sessions.title') }}</h2>
    </div>

    <!-- Mobile Cards -->
    <div class="divide-y divide-slate-800/70 md:hidden">
      <div v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="space-y-1.5 p-4 text-xs">
        <div class="flex items-center justify-between gap-2">
          <p class="truncate font-medium text-white">{{ s.targetName || s.targetId }}</p>
          <span class="shrink-0 font-mono text-[11px] text-slate-300">{{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}</span>
        </div>
        <p class="font-mono text-[11px] text-slate-400">
          {{ t('siteAdmin.vncTargets.sessions.startedPrefix', { time: new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }) }}
        </p>
        <p class="font-mono text-[11px] text-slate-400">
          {{
            t('siteAdmin.vncTargets.sessions.endedPrefix', {
              time: s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.vncTargets.sessions.open'),
            })
          }}
        </p>
        <p v-if="s.closeReason" class="font-mono text-[11px] text-slate-500">
          {{ t('siteAdmin.vncTargets.sessions.reasonPrefix', { reason: s.closeReason }) }}
        </p>
      </div>
      <div v-if="sessions.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
        {{ t('siteAdmin.vncTargets.sessions.empty') }}
      </div>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="border-b border-slate-800 text-slate-400">
          <tr>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.vncTargets.sessions.target') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vncTargets.sessions.started') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vncTargets.sessions.ended') }}</th>
            <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.vncTargets.sessions.traffic') }}</th>
            <th class="whitespace-nowrap px-5 py-2.5 font-medium">{{ t('siteAdmin.vncTargets.sessions.closeReason') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-800/70">
          <tr v-for="s in sessionPag.paginatedItems.value" :key="s.id" class="hover:bg-slate-800/30">
            <td class="px-5 py-2.5 text-slate-200">{{ s.targetName || s.targetId }}</td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
              {{ new Date(s.startedAt).toLocaleString(localeStore.intlLocale) }}
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-400">
              {{ s.endedAt ? new Date(s.endedAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.vncTargets.sessions.open') }}
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 font-mono tabular-nums text-slate-300">{{ formatBytes(s.bytesIn) }} / {{ formatBytes(s.bytesOut) }}</td>
            <td class="px-5 py-2.5 font-mono text-slate-400">{{ s.closeReason || '-' }}</td>
          </tr>
          <tr v-if="sessions.length === 0">
            <td colspan="5" class="px-5 py-6 text-center text-slate-500">{{ t('siteAdmin.vncTargets.sessions.empty') }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="sessionPag.page.value"
      v-model:page-size="sessionPag.pageSize.value"
      :total-items="sessionPag.totalItems.value"
    />
  </section>
</template>
