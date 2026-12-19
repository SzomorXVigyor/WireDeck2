import { isValidIPv4 } from './validation'

function ipv4ToInt(ip: string): number {
  const parts = ip.split('.').map(Number)
  return (((parts[0]! << 24) | (parts[1]! << 16) | (parts[2]! << 8) | parts[3]!) >>> 0)
}

function intToIpv4(n: number): string {
  return [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join('.')
}

/**
 * Computes a subnet-valid example placeholder (e.g. "192.168.10.1 or 192.168.10.0/24")
 * from a list of parent LAN subnets.
 */
export function buildCidrExamplePlaceholder(
  subnets: readonly string[] | undefined,
  formatOr: (a: string, b: string) => string,
): string {
  for (const raw of subnets ?? []) {
    const trimmed = raw.trim()
    const [ip, prefixStr, extra] = trimmed.split('/')
    if (!ip || extra !== undefined || !isValidIPv4(ip)) continue
    if (prefixStr === undefined) return ip
    if (!/^\d{1,2}$/.test(prefixStr)) continue
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) continue
    const mask = prefix === 0 ? 0 : (~0 << (32 - prefix)) >>> 0
    const net = (ipv4ToInt(ip) & mask) >>> 0
    const normalizedCidr = `${intToIpv4(net)}/${prefix}`
    if (prefix === 32) return intToIpv4(net)
    if (prefix === 31) return formatOr(intToIpv4(net), normalizedCidr)
    return formatOr(intToIpv4((net + 1) >>> 0), normalizedCidr)
  }
  return formatOr('192.168.10.1', '192.168.10.0/24')
}

export interface SingleIpv4OrCidrMessages {
  required: string
  invalidCidr: (value: string) => string
  invalidPrefix: (value: string) => string
  prefixRange: string
  invalidIpv4OrCidr: (value: string) => string
}

/**
 * Validates a single IPv4 host address or IPv4 CIDR block.
 */
export function validateSingleIpv4OrCidr(
  val: string,
  messages: SingleIpv4OrCidrMessages,
): string | null {
  const raw = val.trim()
  if (!raw) return messages.required
  if (raw.includes('/')) {
    const [ip, prefixStr, extra] = raw.split('/')
    if (!ip || !prefixStr || extra !== undefined || !isValidIPv4(ip)) {
      return messages.invalidCidr(raw)
    }
    if (!/^\d{1,2}$/.test(prefixStr)) {
      return messages.invalidPrefix(raw)
    }
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) return messages.prefixRange
    return null
  }
  if (!isValidIPv4(raw)) {
    return messages.invalidIpv4OrCidr(raw)
  }
  return null
}
