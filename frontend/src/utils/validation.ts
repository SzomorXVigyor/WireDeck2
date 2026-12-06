import { globalT } from '../locales'

// Client-side validators mirroring backend Huma and WireGuard constraints; each returns an error string or null.
const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const SLUG_RE = /^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$/

// Rejects leading zeros in octets so inputs match Go netip parsing and avoid octal ambiguity.
export function isValidIPv4(input: string): boolean {
  const parts = input.split('.')
  if (parts.length !== 4) return false
  for (const part of parts) {
    if (!/^\d{1,3}$/.test(part)) return false
    if (part.length > 1 && part.startsWith('0')) return false
    const n = Number(part)
    if (n < 0 || n > 255) return false
  }
  return true
}

export function isValidIPv6(input: string): boolean {
  if (!input.includes(':') || input.includes(':::')) return false
  const halves = input.split('::')
  if (halves.length > 2) return false
  const left = halves[0] ? halves[0].split(':') : []
  const right = halves[1] ? halves[1].split(':') : []
  const isGroup = (g: string) => /^[0-9a-fA-F]{1,4}$/.test(g)
  if (!left.every(isGroup) || !right.every(isGroup)) return false
  const total = left.length + right.length
  return halves.length === 2 ? total < 8 : total === 8
}

export function isValidIpAddress(input: string): boolean {
  const trimmed = input.trim()
  if (!trimmed) return false
  return isValidIPv4(trimmed) || isValidIPv6(trimmed)
}

export function validateRequiredText(
  value: string,
  label: string,
  opts: { min?: number; max?: number } = {},
): string | null {
  const trimmed = value.trim()
  if (!trimmed) return globalT('common.validation.required', { label })
  if (opts.min !== undefined && trimmed.length < opts.min) {
    return globalT('common.validation.minLength', { label, min: opts.min })
  }
  if (opts.max !== undefined && trimmed.length > opts.max) {
    return globalT('common.validation.maxLength', { label, max: opts.max })
  }
  return null
}

export function validateOptionalText(value: string, label: string, max: number): string | null {
  if (value.trim().length > max) {
    return globalT('common.validation.maxLength', { label, max })
  }
  return null
}

export function validateIpAddress(value: string, label = globalT('common.validation.ipAddress')): string | null {
  const trimmed = value.trim()
  if (!trimmed) return globalT('common.validation.required', { label })
  if (!isValidIpAddress(trimmed)) {
    return globalT('common.validation.invalidIp', { label })
  }
  return null
}

export function validatePort(value: string | number, label = globalT('common.validation.port')): string | null {
  return validateIntegerRange(value, label, 1, 65535, { required: true })
}

export function validateEmail(value: string, label = globalT('common.validation.email')): string | null {
  const trimmed = value.trim()
  if (!trimmed) return globalT('common.validation.required', { label })
  if (trimmed.length > 254 || !EMAIL_RE.test(trimmed)) {
    return globalT('common.validation.invalidEmail', { label })
  }
  return null
}

export function validateSlug(value: string, label = globalT('common.validation.slug')): string | null {
  const trimmed = value.trim()
  if (!trimmed) return globalT('common.validation.required', { label })
  if (!SLUG_RE.test(trimmed)) {
    return globalT('common.validation.invalidSlug', { label })
  }
  return null
}

export function validateIntegerRange(
  value: string | number,
  label: string,
  min: number,
  max: number,
  opts: { required?: boolean } = { required: true },
): string | null {
  const raw = String(value ?? '').trim()
  if (!raw) {
    return opts.required ? globalT('common.validation.required', { label }) : null
  }
  if (!/^-?\d+$/.test(raw)) {
    return globalT('common.validation.wholeNumber', { label })
  }
  const num = Number(raw)
  if (!Number.isSafeInteger(num) || num < min || num > max) {
    return globalT('common.validation.integerBetween', { label, min, max })
  }
  return null
}

export function validateNumberRange(
  value: string | number,
  label: string,
  min?: number,
  max?: number,
  opts: { required?: boolean } = { required: true },
): string | null {
  const raw = String(value ?? '').trim()
  if (!raw) {
    return opts.required ? globalT('common.validation.required', { label }) : null
  }
  const num = Number(raw)
  if (!Number.isFinite(num)) {
    return globalT('common.validation.validNumber', { label })
  }
  if (min !== undefined && num < min) {
    return globalT('common.validation.minValue', { label, min })
  }
  if (max !== undefined && num > max) {
    return globalT('common.validation.maxValue', { label, max })
  }
  return null
}

// Validates comma-separated IPv4/IPv6 CIDR blocks for WireGuard AllowedIPs; empty input is valid because LAN subnets are optional.
export function validateCidrList(value: string, label = globalT('common.validation.lanSubnets')): string | null {
  const raw = value.trim()
  if (!raw) return null
  const items = raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
  for (const cidr of items) {
    const [ip, prefixStr, extra] = cidr.split('/')
    if (!ip || !prefixStr || extra !== undefined) {
      return globalT('common.validation.cidrFormat', { label, cidr })
    }
    if (!/^\d{1,3}$/.test(prefixStr)) {
      return globalT('common.validation.cidrInvalidPrefix', { label, cidr })
    }
    const prefix = Number(prefixStr)
    if (isValidIPv4(ip)) {
      if (prefix < 0 || prefix > 32) return globalT('common.validation.cidrIpv4PrefixRange', { label, cidr })
    } else if (isValidIPv6(ip)) {
      if (prefix < 0 || prefix > 128) return globalT('common.validation.cidrIpv6PrefixRange', { label, cidr })
    } else {
      return globalT('common.validation.cidrInvalidIp', { label, ip })
    }
  }
  return null
}

export function firstError(errors: Record<string, string | null | undefined>): string | null {
  for (const val of Object.values(errors)) {
    if (val) return val
  }
  return null
}
