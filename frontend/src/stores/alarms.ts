import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiRequest } from '../services/api'
import type { AlarmSeverity, AlarmSummary, GlobalAlarmSummaryResponse } from '../types/webview'

const emptySummary: AlarmSummary = {
  activeCount: 0,
  activeCritical: 0,
  activeWarning: 0,
  activeInfo: 0,
  unacknowledgedCount: 0,
  unacknowledgedCritical: 0,
  unacknowledgedWarning: 0,
  unacknowledgedInfo: 0,
}

export function alarmSeverityTier(critical: number, warning: number): AlarmSeverity {
  if (critical > 0) return 'CRITICAL'
  if (warning > 0) return 'WARNING'
  return 'INFO'
}

export function alarmBadgeSolidClass(severity: AlarmSeverity): string {
  switch (severity) {
    case 'CRITICAL':
      return 'bg-rose-500 text-white'
    case 'WARNING':
      return 'bg-amber-500 text-slate-950'
    default:
      return 'bg-sky-500 text-slate-950'
  }
}

export function alarmBadgeSoftClass(severity: AlarmSeverity): string {
  switch (severity) {
    case 'CRITICAL':
      return 'border-rose-500/40 bg-rose-500/15 text-rose-200'
    case 'WARNING':
      return 'border-amber-500/40 bg-amber-500/15 text-amber-200'
    default:
      return 'border-sky-500/40 bg-sky-500/15 text-sky-200'
  }
}

export const useAlarmStore = defineStore('alarms', () => {
  const summary = ref<AlarmSummary>({ ...emptySummary })
  const bySite = ref<Record<string, number>>({})
  const bySiteSummary = ref<Record<string, AlarmSummary>>({})
  let pollTimer: number | null = null

  async function fetchSummary() {
    try {
      const res = await apiRequest<GlobalAlarmSummaryResponse>('/api/v1/webview/alarms/summary')
      summary.value = { ...emptySummary, ...(res.summary || {}) }
      bySite.value = res.bySite || {}
      bySiteSummary.value = res.bySiteSummary || {}
    } catch {
      // Ignore transient network errors during background badge polling
    }
  }

  // Polls global alarm counts every 15s while the tab is visible to drive navigation and site-card badges.
  function startPolling() {
    if (pollTimer !== null) return
    void fetchSummary()
    pollTimer = window.setInterval(() => {
      if (!document.hidden) {
        void fetchSummary()
      }
    }, 15000)
  }

  function stopPolling() {
    if (pollTimer !== null) {
      window.clearInterval(pollTimer)
      pollTimer = null
    }
    summary.value = { ...emptySummary }
    bySite.value = {}
    bySiteSummary.value = {}
  }

  function siteSummary(siteId: string): AlarmSummary {
    return bySiteSummary.value[siteId] || emptySummary
  }

  function siteUnackedCount(siteId: string): number {
    const s = bySiteSummary.value[siteId]
    return s ? s.unacknowledgedCount : bySite.value[siteId] || 0
  }

  function siteActiveCount(siteId: string): number {
    const s = bySiteSummary.value[siteId]
    return s ? s.activeCount : bySite.value[siteId] || 0
  }

  const globalUnackedBadgeSolidClass = computed(() =>
    alarmBadgeSolidClass(alarmSeverityTier(summary.value.unacknowledgedCritical, summary.value.unacknowledgedWarning)),
  )

  const globalUnackedBadgeSoftClass = computed(() =>
    alarmBadgeSoftClass(alarmSeverityTier(summary.value.unacknowledgedCritical, summary.value.unacknowledgedWarning)),
  )

  function siteUnackedBadgeSolidClass(siteId: string): string {
    const s = siteSummary(siteId)
    return alarmBadgeSolidClass(alarmSeverityTier(s.unacknowledgedCritical, s.unacknowledgedWarning))
  }

  function siteActiveBadgeSolidClass(siteId: string): string {
    const s = siteSummary(siteId)
    return alarmBadgeSolidClass(alarmSeverityTier(s.activeCritical, s.activeWarning))
  }

  function siteActiveBadgeSoftClass(siteId: string): string {
    const s = siteSummary(siteId)
    return alarmBadgeSoftClass(alarmSeverityTier(s.activeCritical, s.activeWarning))
  }

  return {
    summary,
    bySite,
    bySiteSummary,
    fetchSummary,
    startPolling,
    stopPolling,
    siteSummary,
    siteUnackedCount,
    siteActiveCount,
    globalUnackedBadgeSolidClass,
    globalUnackedBadgeSoftClass,
    siteUnackedBadgeSolidClass,
    siteActiveBadgeSolidClass,
    siteActiveBadgeSoftClass,
  }
})
