import type { AlarmEvent } from '../../../types/webview'

export function formatAlarmNumber(val: number | undefined | null, unit?: string): string {
  if (val === undefined || val === null || !Number.isFinite(val)) return '-'
  const txt = Number(val.toFixed(5)).toString()
  return unit ? `${txt} ${unit}` : txt
}

export function formatAlarmDelta(val: number | undefined | null, unit?: string): string {
  if (val === undefined || val === null || !Number.isFinite(val)) return '-'
  const rounded = Number(val.toFixed(5))
  const sign = rounded > 0 ? '+' : ''
  const txt = `${sign}${rounded}`
  return unit ? `${txt} ${unit}` : txt
}

export function eventCurrentValue(ev: AlarmEvent): number {
  return ev.currentValue !== undefined && ev.currentValue !== null ? ev.currentValue : ev.triggeredValue
}

export function eventMaxDelta(ev: AlarmEvent): number {
  return ev.maxDelta !== undefined && ev.maxDelta !== null ? ev.maxDelta : ev.triggeredValue - ev.threshold
}

export function alarmSeverityClasses(sev: string): string {
  switch (sev) {
    case 'CRITICAL':
      return 'border-rose-500/40 bg-rose-500/15 text-rose-300'
    case 'WARNING':
      return 'border-amber-500/40 bg-amber-500/15 text-amber-300'
    default:
      return 'border-sky-500/40 bg-sky-500/15 text-sky-300'
  }
}
