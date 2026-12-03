// Frontend DTOs mirroring webvnc-proxy target and audit session endpoints; stored VNC passwords are never returned.
export interface VncTarget {
  id: string
  siteId: string
  name: string
  host: string
  port: number
  hasPassword: boolean
  isActive: boolean
  createdAt: string
}

export interface VncSession {
  id: string
  targetId?: string | null
  targetName: string
  userId: string
  startedAt: string
  endedAt?: string
  bytesIn: number
  bytesOut: number
  closeReason?: string
}
