// Frontend DTOs mirroring core-iam Huma v2 responses, runner-orchestrator records, and Valkey runtime snapshots.
export type UserStatus = 'INVITED' | 'ACTIVE' | 'DISABLED'
export type SiteRole = 'SITE_OPERATOR' | 'SITE_MEMBER'
export type SiteScopeType = 'SITE' | 'PORTAL'
export type SiteStatus = 'ONLINE' | 'DEGRADED' | 'OFFLINE' | 'UNKNOWN'

export interface RunnerTokenStats {
  tokenId: string
  rxBytes: number
  txBytes: number
  activeStreams: number
  deniedDialsTotal: number
}

export interface PortalEndpoint {
  id: string
  vpnPeerId?: string
  cidr: string
  label: string
  createdAt: string
}

export interface PortalMember {
  userId: string
  email: string
  status: UserStatus
  createdAt: string
}

export interface PortalSummary {
  id: string
  siteId: string
  parentSiteName?: string
  parentVpnMode?: VpnMode
  parentVncEnabled: boolean
  parentWebviewEnabled: boolean
  parentLanSubnets?: string[]
  name: string
  slug: string
  description: string
  isActive: boolean
  status: SiteStatus
  vncEnabled: boolean
  webviewEnabled: boolean
  endpointCount: number
  memberCount: number
  tokenStats?: RunnerTokenStats
  createdAt: string
  updatedAt: string
}

export interface PortalDetail extends PortalSummary {
  endpoints: PortalEndpoint[]
  members: PortalMember[]
  warnings?: string[]
}
export type VpnMode = 'EXTERNAL' | 'MANAGED'
export type VpnPeerType = 'SYSTEM_RELAY' | 'SYSTEM_ADMIN' | 'USER' | 'MANAGEMENT' | 'SITE'
export type VpnConfigFormat = 'WIREGUARD' | 'MIKROTIK'

export interface UserSiteMembership {
  siteId: string
  siteName: string
  siteSlug: string
  role: SiteRole
  scopeType?: SiteScopeType
  parentSiteId?: string
  parentSiteName?: string
}

export interface User {
  id: string
  email: string
  status: UserStatus
  isPlatformAdmin: boolean
  memberships?: UserSiteMembership[]
  createdAt: string
}

export interface WireguardMeta {
  publicKey: string
  clientPublicKey: string
  endpointHost: string
  endpointPort: number
  lanSubnets: string[]
  confFingerprint: string
  mtu?: number
  persistentKeepalive: number
}

export interface SiteLimits {
  maxRouters?: number
  maxChildPeersPerRouter?: number
  maxVpnUsers?: number
  maxSubSites?: number
  maxDevices?: number
  maxRegisters?: number
  maxHistoryPerDevice?: number
  minHistoryPollSeconds?: number
  maxHistoryRetentionDays?: number
  maxStorageMb?: number
}

// Persisted site settings (or sub-site portal) overlaid with live runner status.
export interface Site {
  id: string
  scopeType?: SiteScopeType
  parentSiteId?: string
  parentSiteName?: string
  name: string
  slug?: string
  description?: string
  vpnMode?: VpnMode
  role?: SiteRole
  vncEnabled: boolean
  webviewEnabled: boolean
  isActive: boolean
  status: SiteStatus
  handshakeState: string
  lastHandshakeAt?: string
  lanSubnets?: string[]
  wireguard?: WireguardMeta
  limits?: SiteLimits
  createdAt: string
}

// Autonomous runner/VPN orchestrator host with configured port pools and live heartbeat capacity counts.
export interface VpnNode {
  id: string
  name: string
  label: string
  accessHost: string
  publicHost: string
  apiUrl: string
  enableVpnServers: boolean
  enableTunnels: boolean
  portMin: number
  portMax: number
  tunnelPortMin: number
  tunnelPortMax: number
  isActive: boolean
  online: boolean
  usedPorts: number
  availablePorts: number
  activeVpnCount: number
  activeTunnelCount: number
  version?: string
  lastSeenAt?: string
  createdAt: string
}

export interface MikrotikTemplateSummary {
  key: string
  name: string
  deviceType: string
  description: string
  defaultLanSubnet: string
  // Wired WAN port (e.g. ether1); absent for boards without one (LTE).
  wanInterface?: string
}

// Mirror of pkg/wireguard.MikrotikSettings. Empty fields mean the template default.
export interface MikrotikSettings {
  lanSubnet?: string
  wanMode?: 'DHCP' | 'STATIC'
  wanAddress?: string
  wanGateway?: string
  wanDns?: string[]
}

export interface VpnPeer {
  id: string
  siteId: string
  parentPeerId?: string
  parentPeerName?: string
  wgInterfaceIndex?: number
  wgInterfaceName?: string
  name: string
  peerType: VpnPeerType
  isSystem: boolean
  assignedIp: string
  publicKey: string
  isEnabled: boolean
  configFormat: VpnConfigFormat
  deviceTemplateKey?: string
  deviceSettings?: MikrotikSettings
  notes?: string
  connected: boolean
  endpoint?: string
  lastHandshakeAt?: string
  handshakeAgeSeconds?: number
  rxBytes: number
  txBytes: number
  canDownloadConfig: boolean
  createdAt: string
}

// Mirror of core-iam service.RouterInfoView (MikroTik router state read over the site VPN).
export interface RouterInfo {
  identity: string
  version: string
  boardName: string
  architecture: string
  uptime: string
  freeHddSpace: number
  totalHddSpace: number
  channel: string
  installedVersion: string
  latestVersion: string
  updateStatus: string
  updateAvailable: boolean
  // The selected channel's latest version is older than the installed one: installing downgrades.
  updateIsDowngrade: boolean
}

export interface SiteVpnServer {
  id: string
  siteId: string
  siteName?: string
  siteSlug?: string
  nodeId: string
  nodeName: string
  nodeLabel: string
  publicHost: string
  listenPort: number
  subnetCidr: string
  serverIp: string
  mtu: number
  publicKey: string
  isActive: boolean
  status: string
  observedState?: string
  uptimeSeconds: number
  rxBytes: number
  txBytes: number
  connectedPeers: number
  totalPeers: number
  lastCheckedAt?: string
  lastError?: string
}

export interface SiteVpnDetails {
  server: SiteVpnServer
  peers: VpnPeer[]
}

export interface VpnPeerConfigDownload {
  peerId: string
  peerName: string
  peerType: VpnPeerType
  filename: string
  contentType: string
  format: 'wg_conf' | 'mikrotik_rsc'
  content: string
}

export interface SiteMember {
  userId: string
  email: string
  status: UserStatus
  role: SiteRole
  createdAt: string
}

export interface RunnerPeerStats {
  publicKey: string
  rxBytes: number
  txBytes: number
}

export interface RunnerStats {
  interface?: string
  rxBytes: number
  txBytes: number
  rxBytesPerSec: number
  txBytesPerSec: number
  uptimeSeconds: number
  activeStreams: number
  maxStreams: number
  dialErrorsTotal: number
  streamsRejectedTotal: number
  peers?: RunnerPeerStats[]
  collectedAt: string
}

// Merges persisted runner config (desiredState, image, confFingerprint) with live gRPC health and traffic counters.
export interface RunnerRecord {
  id: string
  siteId: string
  nodeId?: string
  nodeName?: string
  nodeLabel?: string
  grpcPort?: number
  containerName: string
  containerId?: string
  image: string
  confFingerprint?: string
  desiredState: 'RUNNING' | 'STOPPED'
  observedState?: string
  configured?: boolean
  status: SiteStatus
  handshakeState: string
  handshakeAgeSeconds?: number
  lastHandshakeAt?: string
  lastCheckedAt?: string
  lastError?: string
  lastReconciledAt?: string
  stats?: RunnerStats
}

export interface RunnerDetailResponse {
  runner: RunnerRecord
  site?: Site
}

export interface DeviceRuntimeState {
  deviceId: string
  name: string
  healthy: boolean
  failures: number
  nextRetryAt?: string
  inFlight: boolean
  lastPolledAt?: string
}

export interface WebviewActiveSession {
  clientId: string
  userId: string
  userEmail?: string
  connectedAt: string
  subscribedCount: number
  pollIntervalMs: number
}

export interface SiteCacheMetrics {
  webviewSampleCount: number
  goodSamples: number
  staleSamples: number
  badSamples: number
  sampleCacheTtlSeconds: number
  authzCacheEntries: number
}

export interface WebviewRuntime {
  siteId: string
  activeWsClients: number
  subscribedMappings: number
  sessions?: WebviewActiveSession[]
  devices?: DeviceRuntimeState[]
  updatedAt: string
}

export interface VncActiveSession {
  sessionId: string
  siteId: string
  targetId: string
  targetName: string
  userId: string
  userEmail?: string
  startedAt: string
  lastActivityAt: string
  bytesIn: number
  bytesOut: number
  updatedAt: string
}

export interface AlarmPendingRecord {
  ruleId: string
  siteId: string
  sinceAt: string
  lastValue: number
}

export interface SiteTSDBUsage {
  siteId: string
  configuredSeries: number
  activeSeries: number
  rawSamples: number
  agg1mBuckets: number
  agg1hBuckets: number
  estimatedRawBytes: number
  estimatedAgg1mBytes: number
  estimatedAgg1hBytes: number
  estimatedTotalBytes: number
  sharePercent: number
  oldestSampleAt?: string
  newestSampleAt?: string
}

export interface SiteTSDBMetrics extends SiteTSDBUsage {
  available: boolean
  databaseBytes: number
  trackedTablesBytes: number
}

// Aggregated site diagnostics snapshot combining Valkey WebView/VNC/alarm telemetry and TimescaleDB usage.
export interface SiteRuntimeMetricsResponse {
  site: Site
  webview?: WebviewRuntime
  cache: SiteCacheMetrics
  tsdb?: SiteTSDBMetrics
  vncActiveSessions: VncActiveSession[]
  pendingAlarms: AlarmPendingRecord[]
  collectedAt: string
}

export interface AuthResponse {
  accessToken: string
  expiresAt: string
  user: User
}

export interface PublicConfig {
  supportEmail?: string
  environment?: string
}
