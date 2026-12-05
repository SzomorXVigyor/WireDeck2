// Frontend DTOs mirroring webvnc-proxy target and audit session endpoints; stored VNC passwords are never returned.
export type VncAccessMode = 'VIEW_ONLY' | 'INTERACTIVE'

export interface VncTarget {
  id: string
  siteId: string
  portalId?: string
  name: string
  host?: string
  port?: number
  accessMode?: VncAccessMode
  viewOnly?: boolean
  allowCtrlAltDel?: boolean
  hasPassword?: boolean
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
