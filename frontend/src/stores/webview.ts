import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'
import { ApiError, apiRequest } from '../services/api'
import type { AlarmEvent, TelemetrySample, WebviewDashboard, WebviewWorkspace } from '../types/webview'
import { useAlarmStore } from './alarms'
import { useToastStore } from './toast'

export const useWebviewStore = defineStore('webview', () => {
  const connectionState = ref<'disconnected' | 'connecting' | 'connected' | 'error'>('disconnected')
  const connectionError = ref('')
  const samples = shallowRef<Record<string, TelemetrySample>>({})
  const siteDashboards = ref<Record<string, WebviewDashboard[]>>({})
  const alarmListeners = new Set<(ev: AlarmEvent) => void>()

  function subscribeAlarmEvents(cb: (ev: AlarmEvent) => void): () => void {
    alarmListeners.add(cb)
    return () => {
      alarmListeners.delete(cb)
    }
  }

  let activeSiteId = ''
  let subscribedIds: string[] = []
  let activePollIntervalMs = 1000
  let ws: WebSocket | null = null
  let pingTimer: number | null = null
  let reconnectTimer: number | null = null
  let intentionalClose = false
  let visibilityBound = false
  let connectionErrorNotified = false
  let connectSeq = 0
  let reconnectAttempt = 0

  function teardownSocket(sock: WebSocket | null) {
    if (!sock) return
    sock.onopen = null
    sock.onmessage = null
    sock.onerror = null
    sock.onclose = null
    try {
      sock.close()
    } catch {
      // ignore teardown error
    }
  }

  function nextBackoffMs(): number {
    const delay = Math.min(30000, 3000 * Math.pow(2, Math.min(reconnectAttempt, 4)))
    reconnectAttempt += 1
    return delay
  }

  async function fetchSiteDashboards(siteId: string): Promise<WebviewDashboard[]> {
    if (!siteId) return []
    try {
      const wsData = await apiRequest<WebviewWorkspace>(`/api/v1/webview/sites/${siteId}/workspace`)
      const list = wsData.dashboards || []
      siteDashboards.value = { ...siteDashboards.value, [siteId]: list }
      return list
    } catch {
      return siteDashboards.value[siteId] || []
    }
  }

  function setSiteDashboards(siteId: string, list: WebviewDashboard[]) {
    siteDashboards.value = { ...siteDashboards.value, [siteId]: list }
  }

  function handleVisibilityChange() {
    if (!ws || ws.readyState !== WebSocket.OPEN) return
    if (document.hidden) {
      ws.send(JSON.stringify({ type: 'unsubscribe' }))
    } else if (subscribedIds.length > 0) {
      ws.send(JSON.stringify({ type: 'subscribe', mappingIds: subscribedIds, pollIntervalMs: activePollIntervalMs }))
    }
  }

  function applySamples(list: TelemetrySample[]) {
    if (!list || list.length === 0) return
    const nextSamples = { ...samples.value }
    for (const s of list) {
      nextSamples[s.mappingId] = s
    }
    samples.value = nextSamples
  }

  function clearTimers() {
    if (pingTimer !== null) {
      window.clearInterval(pingTimer)
      pingTimer = null
    }
    if (reconnectTimer !== null) {
      window.clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
  }

  function disconnect() {
    intentionalClose = true
    connectSeq += 1
    reconnectAttempt = 0
    clearTimers()
    if (visibilityBound) {
      document.removeEventListener('visibilitychange', handleVisibilityChange)
      visibilityBound = false
    }
    teardownSocket(ws)
    ws = null
    activeSiteId = ''
    subscribedIds = []
    connectionErrorNotified = false
    connectionState.value = 'disconnected'
    connectionError.value = ''
  }

  async function openSocket(siteId: string) {
    const seq = ++connectSeq
    clearTimers()
    teardownSocket(ws)
    ws = null

    connectionState.value = 'connecting'
    connectionError.value = ''
    try {
      const ticket = await apiRequest<{ ticket: string; expiresAt: string }>(
        `/api/v1/webview/sites/${siteId}/ws-ticket`,
        { method: 'POST' },
      )
      if (seq !== connectSeq || intentionalClose || activeSiteId !== siteId) return

      const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
      const url = `${proto}//${window.location.host}/api/v1/webview/stream?ticket=${encodeURIComponent(ticket.ticket)}`
      const sock = new WebSocket(url)
      ws = sock

      sock.onopen = () => {
        if (ws !== sock || seq !== connectSeq) return
        reconnectAttempt = 0
        connectionState.value = 'connected'
        connectionError.value = ''
        connectionErrorNotified = false
        if (!document.hidden && subscribedIds.length > 0) {
          sock.send(JSON.stringify({ type: 'subscribe', mappingIds: subscribedIds, pollIntervalMs: activePollIntervalMs }))
        }
        pingTimer = window.setInterval(() => {
          if (ws === sock && sock.readyState === WebSocket.OPEN) {
            sock.send(JSON.stringify({ type: 'ping' }))
          }
        }, 15000)
      }

      sock.onmessage = (evt) => {
        if (ws !== sock || seq !== connectSeq) return
        try {
          const msg = JSON.parse(String(evt.data)) as {
            type?: string
            samples?: TelemetrySample[]
            alarm?: AlarmEvent
          }
          if ((msg.type === 'snapshot' || msg.type === 'value_update') && Array.isArray(msg.samples)) {
            applySamples(msg.samples)
          } else if (msg.type === 'alarm_event' && msg.alarm) {
            for (const cb of alarmListeners) {
              cb(msg.alarm)
            }
            void useAlarmStore().fetchSummary()
          }
        } catch {
          // ignore malformed frames
        }
      }

      sock.onerror = () => {
        if (ws !== sock || seq !== connectSeq) return
        connectionError.value = 'Telemetry WebSocket error'
      }

      sock.onclose = (ev) => {
        if (ws !== sock) return
        ws = null
        clearTimers()
        if (seq !== connectSeq || intentionalClose || activeSiteId !== siteId) return

        connectionState.value = 'error'
        // Stop retrying on terminal auth/policy close codes
        if (ev.code === 1008 || ev.code === 4001 || ev.code === 4003 || ev.code === 4004) {
          return
        }
        if (!connectionErrorNotified) {
          connectionErrorNotified = true
          useToastStore().error(
            connectionError.value || 'Connection to live telemetry lost. Reconnecting...',
            'Connection Problem',
          )
        }
        const delay = nextBackoffMs()
        reconnectTimer = window.setTimeout(() => {
          if (seq === connectSeq && !intentionalClose && activeSiteId === siteId) {
            void openSocket(siteId)
          }
        }, delay)
      }
    } catch (err) {
      if (seq !== connectSeq || intentionalClose || activeSiteId !== siteId) return
      connectionState.value = 'error'
      connectionError.value = err instanceof Error ? err.message : 'Failed to connect telemetry stream'
      // Do not loop forever on terminal authorization/not-found failures (e.g. disabled site or expired session)
      if (err instanceof ApiError && (err.status === 401 || err.status === 403 || err.status === 404)) {
        return
      }
      if (!connectionErrorNotified) {
        connectionErrorNotified = true
        useToastStore().error(err, 'Connection Problem')
      }
      const delay = nextBackoffMs()
      reconnectTimer = window.setTimeout(() => {
        if (seq === connectSeq && !intentionalClose && activeSiteId === siteId) {
          void openSocket(siteId)
        }
      }, delay)
    }
  }

  function connect(siteId: string, mappingIds: string[], pollIntervalMs = 1000) {
    const uniqueIds = Array.from(new Set(mappingIds.filter(Boolean)))
    const clampedPoll = Math.max(1000, Math.min(60000, Math.round(pollIntervalMs || 1000)))
    activePollIntervalMs = clampedPoll

    if (activeSiteId !== siteId) {
      disconnect()
      samples.value = {}
      intentionalClose = false
      activeSiteId = siteId
      subscribedIds = uniqueIds
      activePollIntervalMs = clampedPoll
      if (!visibilityBound) {
        document.addEventListener('visibilitychange', handleVisibilityChange)
        visibilityBound = true
      }
      void openSocket(siteId)
      return
    }

    subscribedIds = uniqueIds
    if (ws && ws.readyState === WebSocket.OPEN && !document.hidden) {
      ws.send(JSON.stringify({ type: 'unsubscribe' }))
      if (uniqueIds.length > 0) {
        ws.send(JSON.stringify({ type: 'subscribe', mappingIds: uniqueIds, pollIntervalMs: clampedPoll }))
      }
    }
  }

  async function writeValue(siteId: string, mappingId: string, value: number, pulseMs?: number) {
    await apiRequest(`/api/v1/webview/sites/${siteId}/write`, {
      method: 'POST',
      body: JSON.stringify({
        mappingId,
        value,
        ...(pulseMs && pulseMs > 0 ? { pulseMs } : {}),
      }),
    })
  }

  function reset() {
    disconnect()
    samples.value = {}
    siteDashboards.value = {}
  }

  return {
    connectionState,
    connectionError,
    samples,
    siteDashboards,
    fetchSiteDashboards,
    setSiteDashboards,
    subscribeAlarmEvents,
    connect,
    disconnect,
    reset,
    writeValue,
  }
})
