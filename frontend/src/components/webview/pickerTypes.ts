import type { ModbusTCPAttributes } from '../../types/webview'
import { isValidIpAddress } from '../../utils/validation'

export type ResourceCategory = 'devices' | 'mappings' | 'dashboards' | 'history' | 'alarms'

export const RESOURCE_CATEGORIES: ResourceCategory[] = [
  'devices',
  'mappings',
  'dashboards',
  'history',
  'alarms',
]

export interface PickerItem {
  id: string
  title: string
  subtitle?: string
  meta?: string
  deviceName?: string
  searchText: string
  deviceId?: string
  registerIds?: string[]
  payload?: unknown
}

export interface PickerDataset {
  devices: PickerItem[]
  mappings: PickerItem[]
  dashboards: PickerItem[]
  history: PickerItem[]
  alarms: PickerItem[]
}

export interface PickerSelection {
  devices: string[]
  mappings: string[]
  dashboards: string[]
  history: string[]
  alarms: string[]
}

export function conditionSymbol(c: string): string {
  switch (c) {
    case 'GT':
      return '>'
    case 'GTE':
      return '>='
    case 'LT':
      return '<'
    case 'LTE':
      return '<='
    case 'EQ':
      return '=='
    case 'NEQ':
      return '!='
    default:
      return c
  }
}

export function formatPollShort(
  sec: number,
  t: (key: string, params?: Record<string, unknown>) => string,
): string {
  if (sec < 60) return t('siteAdmin.subSiteImport.pollSec', { n: sec })
  if (sec < 3600) return t('siteAdmin.subSiteImport.pollMin', { n: Math.round(sec / 60) })
  return t('siteAdmin.subSiteImport.pollHour', { n: Math.round(sec / 3600) })
}

export function registerMeta(
  a: Partial<ModbusTCPAttributes> | undefined,
  t: (key: string, params?: Record<string, unknown>) => string,
): string {
  const unit = t('siteAdmin.webviewManage.registers.unitTag', { id: a?.slaveAddress ?? 1 })
  return `${unit} | ${a?.functionCode ?? ''} @ ${a?.registerAddress ?? 0} [${a?.dataType ?? ''}]`
}

function parseIPv4(ip: string): number | null {
  const parts = ip.trim().split('.')
  if (parts.length !== 4) return null
  let num = 0
  for (const p of parts) {
    if (!/^\d{1,3}$/.test(p)) return null
    const octet = Number(p)
    if (octet < 0 || octet > 255) return null
    num = ((num << 8) | octet) >>> 0
  }
  return num
}

export function isIpInCidrs(rawIp: string, cidrs: string[]): boolean {
  const s = rawIp.trim()
  if (!isValidIpAddress(s)) return false
  if (!cidrs || cidrs.length === 0) return false
  const ip4 = parseIPv4(s)
  if (ip4 === null) {
    // IPv6 literal: allow client-side when any IPv6 CIDR exists; backend validates exact prefix.
    return cidrs.some((c) => c.includes(':'))
  }
  for (const cidr of cidrs) {
    const [net, prefixStr] = cidr.trim().split('/')
    const net4 = parseIPv4(net || '')
    if (net4 === null) continue
    const prefix = Number(prefixStr)
    if (!Number.isInteger(prefix) || prefix < 0 || prefix > 32) continue
    const mask = prefix === 0 ? 0 : (0xffffffff << (32 - prefix)) >>> 0
    if ((ip4 & mask) >>> 0 === (net4 & mask) >>> 0) return true
  }
  return false
}

const BLOCKED_MANAGEMENT_PORTS = new Set([21, 22, 23, 80, 443, 8291, 8728, 8729])

export function isBlockedManagementPort(port: number): boolean {
  return BLOCKED_MANAGEMENT_PORTS.has(port)
}

export function utf8ByteLength(s: string): number {
  return new TextEncoder().encode(s).length
}
