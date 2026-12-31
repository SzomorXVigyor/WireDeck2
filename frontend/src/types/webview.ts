// Frontend DTOs mirroring webview-engine Huma v2 responses and WebSocket telemetry/alarm payloads.
export type DeviceProtocol = 'MODBUS_TCP'

export interface WebviewDevice {
  id: string
  siteId: string
  name: string
  host: string
  port: number
  protocol: DeviceProtocol
  isActive: boolean
  createdAt: string
}

export type ModbusFunctionCode = 'READ_COIL' | 'READ_DISCRETE' | 'READ_HOLDING' | 'READ_INPUT'
export type ModbusDataType = 'BOOL' | 'UINT16' | 'INT16' | 'UINT32' | 'INT32' | 'FLOAT32'
export type ModbusWordOrder = 'BIG' | 'LITTLE'
export type ModbusAccessMode = 'READ' | 'READ_WRITE'

export interface ModbusTCPAttributes {
  slaveAddress: number
  functionCode: ModbusFunctionCode
  registerAddress: number
  dataType: ModbusDataType
  wordOrder: ModbusWordOrder
  accessMode: ModbusAccessMode
  unit?: string
  precision?: number
}

export interface RegisterMapping {
  id: string
  deviceId?: string
  siteId: string
  name: string
  protocolAttributes: ModbusTCPAttributes & Record<string, unknown>
  isActive: boolean
}

export interface RegisterImportFormat {
  id: string
  name: string
  description: string
  extensions: string[]
  protocol: DeviceProtocol
}

export interface ImportedRegisterPreviewItem {
  line: number
  name: string
  originalName: string
  renamed: boolean
  protocolAttributes: ModbusTCPAttributes & Record<string, unknown>
  description?: string
}

export interface RegisterFileImportResult {
  dryRun: boolean
  format: string
  deviceId: string
  totalParsed: number
  importedCount: number
  renamedCount: number
  skippedCount: number
  warnings?: string[]
  items: ImportedRegisterPreviewItem[]
}

export interface HistoryEntry {
  id: string
  siteId: string
  registerMappingId: string
  pollIntervalSeconds: number
  retentionDays: number
  isActive: boolean
  createdAt: string
}

export type WidgetType =
  | 'display'
  | 'lamp'
  | 'switch'
  | 'button'
  | 'number_input'
  | 'graph'
  | 'multistate_display'
  | 'multistate_selector'
export type GraphTimeRange = '5m' | '15m' | '1h' | '6h' | '24h' | '7d'
export type FontSizeOption = 'sm' | 'md' | 'lg' | 'xl'
export type LampMode = 'off' | 'blink' | 'on'
export type ColorPresetOption = 'tile_accent' | 'emerald' | 'sky' | 'rose' | 'amber' | 'slate' | 'indigo'
// `(string & {})` preserves IDE autocomplete for presets while allowing custom #rrggbb hex values.
export type ColorOption = ColorPresetOption | (string & {})
export type TileSize = 'sm' | 'wide' | 'tall' | 'lg' | 'xl'
export type TileAccentPreset = 'default' | 'sky' | 'emerald' | 'amber' | 'rose' | 'indigo'
export type TileAccent = TileAccentPreset | (string & {})
export type TileDensity = 'compact' | 'comfortable' | 'spacious'

export interface GraphSeriesConfig {
  registerMappingId: string
  color: ColorOption
  label?: string
  unit?: string
  precision?: number
}

export interface DashboardLayoutConfig {
  density?: TileDensity
}

export interface LampStateConfig {
  mode: LampMode
  color: ColorOption
  text: string
}

export interface MultiStateItemConfig {
  value: number
  text: string
  color: ColorOption
}

export interface WebviewWidget {
  id: string
  dashboardId: string
  registerMappingId?: string
  name: string
  widgetType: WidgetType
  sortOrder: number
  style: Record<string, unknown>
  extra: Record<string, unknown>
}

export interface WebviewDashboard {
  id: string
  siteId: string
  name: string
  layout: Record<string, unknown>
  isDefault: boolean
  sortOrder: number
  pollIntervalMs: number
  widgets: WebviewWidget[]
}

export interface WebviewWorkspace {
  dashboards: WebviewDashboard[]
  mappings: RegisterMapping[]
  devices: WebviewDevice[]
}

export type TelemetryQuality = 'GOOD' | 'STALE' | 'BAD'

// Live WS samples carry raw numeric values; decimal scaling is applied client-side via decodePrecision.
export interface TelemetrySample {
  siteId: string
  mappingId: string
  value: number | null
  quality: TelemetryQuality
  error?: string
  timestamp: string
}

export interface HistoryKeyInfo {
  entryId: string
  registerMappingId: string
  deviceId: string
  deviceName: string
  protocol: string
  registerName: string
  dataType: string
  unit: string
  precision: number
  pollIntervalSeconds: number
  retentionDays: number
  isActive: boolean
}

export interface HistoryPoint {
  time: string
  value: number | null
  min?: number | null
  max?: number | null
  count: number
}

export interface HistorySeries {
  registerMappingId: string
  deviceName: string
  registerName: string
  unit: string
  precision: number
  points: HistoryPoint[]
}

export interface HistoryQueryResponse {
  resolution: string
  from: string
  to: string
  series: HistorySeries[]
}

// Alarm contracts mirror AlarmRuleView and AlarmEventView in services/webview-engine/internal/engine/alarms.go.
export type AlarmCondition = 'GT' | 'GTE' | 'LT' | 'LTE' | 'EQ' | 'NEQ'
export type AlarmSeverity = 'INFO' | 'WARNING' | 'CRITICAL'
export type AlarmState = 'ACTIVE' | 'CLEARED'
export type AlarmRuntimeStatus = 'NORMAL' | 'PENDING' | 'ACTIVE'

export interface AlarmRule {
  id: string
  siteId: string
  registerMappingId: string
  registerName: string
  deviceName: string
  unit: string
  precision: number
  name: string
  condition: AlarmCondition
  threshold: number
  clearDeadband: number
  holdSeconds: number
  pollIntervalSeconds: number
  severity: AlarmSeverity
  notifyEmails: string[]
  notifyOnClear: boolean
  emailSubjectTemplate: string
  emailBodyTemplate: string
  clearEmailSubjectTemplate: string
  clearEmailBodyTemplate: string
  emailTimezone: string
  emailIncludeDetails: boolean
  isActive: boolean
  runtimeStatus: AlarmRuntimeStatus
  createdAt: string
  updatedAt: string
}

export interface AlarmEvent {
  id: string
  siteId: string
  siteName: string
  ruleId?: string
  registerMappingId?: string
  ruleName: string
  registerName: string
  condition: AlarmCondition
  threshold: number
  unit: string
  severity: AlarmSeverity
  state: AlarmState
  isStale: boolean
  occurredAt: string
  triggeredAt: string
  triggeredValue: number
  currentValue?: number
  maxDelta?: number
  clearedAt?: string
  clearedValue?: number
  acknowledgedAt?: string
  acknowledgedByUserId?: string
  acknowledgedByEmail?: string
  ackNote?: string
  notifiedAt?: string
  notifyFailed: boolean
  notifyError?: string
}

export interface AlarmSummary {
  activeCount: number
  activeCritical: number
  activeWarning: number
  activeInfo: number
  unacknowledgedCount: number
  unacknowledgedCritical: number
  unacknowledgedWarning: number
  unacknowledgedInfo: number
}

export interface AlarmEventsResponse {
  events: AlarmEvent[]
  summary: AlarmSummary
  usersResolved?: boolean
}

export interface GlobalAlarmSummaryResponse {
  summary: AlarmSummary
  bySite: Record<string, number>
  bySiteSummary?: Record<string, AlarmSummary>
}

export interface ImportableMapping extends RegisterMapping {
  deviceName: string
  deviceHost: string
}

export interface ImportableDashboard {
  id: string
  name: string
  pollIntervalMs: number
  widgetCount: number
  registerMappingIds: string[]
}

export interface ImportableHistoryEntry extends HistoryEntry {
  deviceId: string
  registerName: string
  deviceName: string
  deviceHost: string
}

export interface ImportableAlarmRule extends AlarmRule {
  deviceId: string
}

export interface PortalImportableResponse {
  devices: WebviewDevice[]
  mappings: ImportableMapping[]
  dashboards: ImportableDashboard[]
  historyEntries: ImportableHistoryEntry[]
  alarmRules: ImportableAlarmRule[]
}

export interface HistoryEntryStorageEstimate {
  entryId: string
  registerMappingId: string
  deviceName: string
  registerName: string
  pollIntervalSeconds: number
  effectivePollSeconds: number
  retentionDays: number
  effectiveRetentionDays: number
  isActive: boolean
  estimatedRawBytes: number
  estimatedAggBytes: number
  estimatedTotalBytes: number
}

/** Limits in force on a site. Dashboards, tiles and alarm rules are fixed by the platform. */
export interface WebviewLimits {
  maxDevices: number
  maxRegisters: number
  maxHistoryEntries: number
  maxDashboards: number
  maxWidgetsPerDashboard: number
  maxAlarmRules: number
  minHistoryPollSeconds: number
  maxHistoryRetentionDays: number
}

export interface SiteStorageMetrics {
  historyAvailable: boolean
  usedBytes: number
  agg1mBuckets: number
  agg1hBuckets: number
  oldestSampleAt?: string
  newestSampleAt?: string
  allocatedBytes: number
  maxStorageBytes?: number
  totalRegisters: number
  maxRegisters: number
  totalDevices: number
  maxDevices: number
  totalDashboards: number
  maxDashboards: number
  totalAlarmRules: number
  maxAlarmRules: number
  activeHistoryEntries: number
  totalHistoryEntries: number
  maxHistoryEntries: number
  entries: HistoryEntryStorageEstimate[]
  collectedAt: string
}

export interface PortalImportResult {
  importedDevices: number
  importedMappings: number
  importedDashboards: number
  importedHistoryEntries: number
  importedAlarmRules: number
}

export type WriteAuditStatus = 'OK' | 'FAILED'

export interface WebviewWriteAudit {
  id: string
  siteId: string
  deviceId?: string
  deviceName: string
  registerMappingId?: string
  registerName: string
  unit?: string
  precision: number
  dataType?: string
  value: number
  pulseMs?: number
  status: WriteAuditStatus
  errorMessage?: string
  userId: string
  userEmail?: string
  userRole?: string
  createdAt: string
}

export interface WebviewWriteAuditsResponse {
  entries: WebviewWriteAudit[]
  usersResolved: boolean
  hasMore: boolean
  nextBefore?: string
}

export interface VConfExportResult {
  filename: string
  document: Record<string, unknown>
}

export interface VConfPreviewDevice {
  key: string
  name: string
  host: string
  port: number
  protocol: DeviceProtocol
  isActive: boolean
  existsOnSite: boolean
  suggestedName?: string
  hostAllowed: boolean
}

export interface VConfPreviewMapping {
  key: string
  name: string
  deviceName: string
  protocolAttributes: ModbusTCPAttributes & Record<string, unknown>
  isActive: boolean
  existsOnSite: boolean
  suggestedName?: string
}

export interface VConfPreviewDashboard {
  key: string
  name: string
  pollIntervalMs: number
  widgetCount: number
  registerNames: string[]
  existsOnSite: boolean
  suggestedName?: string
}

export interface VConfPreviewHistory {
  key: string
  registerName: string
  deviceName: string
  pollIntervalSeconds: number
  retentionDays: number
  isActive: boolean
  existsOnSite: boolean
}

export interface VConfPreviewAlarm {
  key: string
  name: string
  registerName: string
  deviceName: string
  condition: AlarmCondition
  threshold: number
  severity: AlarmSeverity
  notifyEmails: string[]
  pollIntervalSeconds: number
  isActive: boolean
  existsOnSite: boolean
  suggestedName?: string
}

export interface VConfPreviewResult {
  sourceSiteName?: string
  exportedAt: string
  vpnMode?: string
  lanSubnets: string[]
  managedEndpoints?: string[]
  existingDeviceNames: string[]
  existingMappingNames: string[]
  existingDashboardNames: string[]
  existingAlarmNames: string[]
  devices: VConfPreviewDevice[]
  mappings: VConfPreviewMapping[]
  dashboards: VConfPreviewDashboard[]
  historyEntries: VConfPreviewHistory[]
  alarmRules: VConfPreviewAlarm[]
}

export interface VConfImportResult {
  created: number
  renamed: number
  overwritten: number
  skipped: number
}
