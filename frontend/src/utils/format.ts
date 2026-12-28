import { getActiveIntlLocale, globalT } from '../locales'

export function formatBytes(bytes?: number | null): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes) || bytes < 0) {
    return '-'
  }
  if (bytes < 1024) return `${Math.round(bytes)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let val = bytes / 1024
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)} ${units[idx]}`
}

export function formatByteRate(bytesPerSec?: number | null): string {
  if (bytesPerSec === undefined || bytesPerSec === null || !Number.isFinite(bytesPerSec) || bytesPerSec < 0) {
    return '-'
  }
  if (bytesPerSec < 1024) return `${bytesPerSec < 10 && bytesPerSec > 0 ? bytesPerSec.toFixed(1) : Math.round(bytesPerSec)} B/s`
  const units = ['KB/s', 'MB/s', 'GB/s']
  let val = bytesPerSec / 1024
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)} ${units[idx]}`
}

export function formatDurationSeconds(totalSeconds?: number | null): string {
  if (totalSeconds === undefined || totalSeconds === null || !Number.isFinite(totalSeconds) || totalSeconds < 0) {
    return '-'
  }
  const s = Math.floor(totalSeconds)
  if (s < 60) return globalT('common.duration.seconds', { n: s })
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  const mins = Math.floor((s % 3600) / 60)
  const secs = s % 60
  if (days > 0) return globalT('common.duration.daysHours', { d: days, h: hours })
  if (hours > 0) return globalT('common.duration.hoursMinutes', { h: hours, m: mins })
  return globalT('common.duration.minutesSeconds', { m: mins, s: secs })
}

export function formatElapsedSince(iso?: string | null, nowMs: number = Date.now()): string {
  if (!iso) return '-'
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return '-'
  const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000))
  return formatDurationSeconds(diffSec)
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleString(getActiveIntlLocale())
}

export function formatHandshakeState(state?: string | null): string {
  if (!state) return globalT('common.duration.unspecified')
  return state.replace(/^HANDSHAKE_STATE_/, '').replace(/_/g, ' ')
}

export function shortKey(key?: string | null, head = 12, tail = 8): string {
  if (!key) return '-'
  if (key.length <= head + tail + 3) return key
  return `${key.slice(0, head)}...${key.slice(-tail)}`
}

/**
 * Returns a subnet-valid example IPv4 host address for endpoint/device placeholders
 * (e.g. "172.22.0.0/16" -> "172.22.2.1", "192.168.10.0/24" -> "192.168.10.1").
 */
export function subnetPlaceholderIp(lanSubnets?: readonly string[] | null, fallback = '172.22.2.1'): string {
  if (!lanSubnets || lanSubnets.length === 0) return fallback
  for (const raw of lanSubnets) {
    const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/.exec(raw.trim())
    if (!m) continue
    const a = Number(m[1])
    const b = Number(m[2])
    const c = Number(m[3])
    const d = Number(m[4])
    const bits = Number(m[5])
    if (a > 255 || b > 255 || c > 255 || d > 255 || bits < 0 || bits > 32) continue
    const ipInt = (((a << 24) | (b << 16) | (c << 8) | d) >>> 0)
    const mask = bits === 0 ? 0 : ((0xffffffff << (32 - bits)) >>> 0)
    const netInt = (ipInt & mask) >>> 0
    if (bits === 32) {
      return `${a}.${b}.${c}.${d}`
    }
    if (bits <= 16) {
      const na = (netInt >>> 24) & 255
      const nb = (netInt >>> 16) & 255
      return `${na}.${nb}.2.1`
    }
    const hostInt = (netInt + 1) >>> 0
    return `${(hostInt >>> 24) & 255}.${(hostInt >>> 16) & 255}.${(hostInt >>> 8) & 255}.${hostInt & 255}`
  }
  return fallback
}

const POLL_INTERVAL_LABELS: Record<number, string> = {
  5: 'siteAdmin.webviewManage.options.poll5s',
  10: 'siteAdmin.webviewManage.options.poll10s',
  15: 'siteAdmin.webviewManage.options.poll15s',
  30: 'siteAdmin.webviewManage.options.poll30s',
  60: 'siteAdmin.webviewManage.options.poll1m',
  300: 'siteAdmin.webviewManage.options.poll5m',
  900: 'siteAdmin.webviewManage.options.poll15m',
  3600: 'siteAdmin.webviewManage.options.poll1h',
}

const RETENTION_LABELS: Record<number, string> = {
  1: 'siteAdmin.webviewManage.options.retention1d',
  7: 'siteAdmin.webviewManage.options.retention7d',
  30: 'siteAdmin.webviewManage.options.retention30d',
  90: 'siteAdmin.webviewManage.options.retention90d',
  365: 'siteAdmin.webviewManage.options.retention365d',
}

/** Selectable history poll intervals (seconds) and retention periods (days), ascending. */
export const POLL_INTERVALS = Object.keys(POLL_INTERVAL_LABELS).map(Number)
export const RETENTION_DAYS = Object.keys(RETENTION_LABELS).map(Number)

export function formatPollInterval(sec: number): string {
  const key = POLL_INTERVAL_LABELS[sec]
  return key ? globalT(key) : globalT('siteAdmin.webviewManage.options.pollSecFallback', { sec })
}

export function formatRetention(days: number): string {
  const key = RETENTION_LABELS[days]
  return key ? globalT(key) : globalT('siteAdmin.webviewManage.options.retentionDaysFallback', { days })
}
