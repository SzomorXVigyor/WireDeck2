<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import RFB from '@novnc/novnc'
import {
  ChevronDown,
  ChevronUp,
  Eye,
  EyeOff,
  KeyRound,
  Maximize2,
  Minimize2,
  Monitor,
  Plug,
  PowerOff,
  Scan,
  SlidersHorizontal,
  Terminal,
  Timer,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import type { VncTarget } from '../../types/vnc'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'

type QualityPresetKey = 'high' | 'balanced' | 'low' | 'performance'

const QUALITY_PRESETS: Record<QualityPresetKey, { quality: number; compression: number }> = {
  high: { quality: 9, compression: 1 },
  balanced: { quality: 6, compression: 2 },
  low: { quality: 2, compression: 6 },
  performance: { quality: 0, compression: 0 },
}

const { t } = useI18n()

const qualityPresetOptions = computed<SelectOption<QualityPresetKey>[]>(() => [
  { value: 'high', label: t('operator.vncSession.quality.high') },
  { value: 'balanced', label: t('operator.vncSession.quality.balanced') },
  { value: 'low', label: t('operator.vncSession.quality.low') },
  { value: 'performance', label: t('operator.vncSession.quality.performance') },
])

const route = useRoute()
const siteId = computed(() => String(route.params.siteId || ''))
const targetId = computed(() => String(route.params.targetId || ''))

const target = ref<VncTarget | null>(null)
const status = ref<'idle' | 'connecting' | 'connected' | 'disconnected' | 'error'>('idle')
const statusMsg = ref<string>(t('operator.vncSession.status.loadingEndpoint'))
const scaleViewport = ref(true)
const viewOnly = ref(false)
const viewOnlyLocked = computed(() => Boolean(target.value?.viewOnly))
const qualityPreset = ref<QualityPresetKey>('balanced')
const isFullscreen = ref(false)
const barHidden = ref(false)
const isMobileLandscape = ref(false)
const hideTouchCursor = ref(
  typeof window !== 'undefined' && Boolean(window.matchMedia?.('(pointer: coarse)').matches),
)
const mobileMenuOpen = ref(false)
const mobileMenuRef = ref<HTMLElement | null>(null)
let landscapeMq: MediaQueryList | null = null

// Connection-time VNC credential prompt (used only when target has no saved server-side password)
const authPromptVisible = ref(false)
const authNeedUsername = ref(false)
const authUsername = ref('')
const authPassword = ref('')
const authModalRef = ref<HTMLElement | null>(null)
const authUsernameInput = ref<HTMLInputElement | null>(null)
const authPasswordInput = ref<HTMLInputElement | null>(null)

const screenHost = ref<HTMLElement | null>(null)
let rfb: RFB | null = null
let lastSecurityError = ''

// The proxy closes a session after idleTimeoutSeconds without input; warn this many seconds before so the user can continue.
const IDLE_WARN_SECONDS = 30
const idleWarnVisible = ref(false)
const idleSecondsLeft = ref(0)
const idleModalRef = ref<HTMLElement | null>(null)
const idleContinueBtn = ref<HTMLButtonElement | null>(null)
let sessionId = ''
let idleCheckTimer: ReturnType<typeof setTimeout> | undefined
let idleCountdownTimer: ReturnType<typeof setInterval> | undefined

function clearIdleWatch() {
  clearTimeout(idleCheckTimer)
  clearInterval(idleCountdownTimer)
  idleCheckTimer = undefined
  idleCountdownTimer = undefined
  idleWarnVisible.value = false
}

function scheduleIdleCheck(remainingSeconds: number) {
  clearIdleWatch()
  idleCheckTimer = setTimeout(() => void checkIdle(), Math.max(0, remainingSeconds - IDLE_WARN_SECONDS) * 1000)
}

function idlePath(action: 'idle' | 'keepalive') {
  return `/api/v1/vnc/sites/${siteId.value}/sessions/${sessionId}/${action}`
}

async function checkIdle() {
  if (!rfb || status.value !== 'connected') return
  try {
    const res = await apiRequest<{ idleRemainingSeconds: number }>(idlePath('idle'))
    if (res.idleRemainingSeconds > IDLE_WARN_SECONDS) {
      scheduleIdleCheck(res.idleRemainingSeconds) // there was input in the meantime
      return
    }
    idleSecondsLeft.value = res.idleRemainingSeconds
    idleWarnVisible.value = true
    void nextTick(() => idleContinueBtn.value?.focus())
    idleCountdownTimer = setInterval(() => {
      if (idleSecondsLeft.value > 0) idleSecondsLeft.value--
    }, 1000)
  } catch {
    idleCheckTimer = setTimeout(() => void checkIdle(), 5000)
  }
}

async function continueSession() {
  try {
    const res = await apiRequest<{ idleRemainingSeconds: number }>(idlePath('keepalive'), { method: 'POST' })
    scheduleIdleCheck(res.idleRemainingSeconds)
    rfb?.focus()
  } catch {
    // The session is already gone; the disconnect handler updates the status.
  }
}

const statusDotClass = computed(() => {
  switch (status.value) {
    case 'connected':
      return 'bg-emerald-400'
    case 'connecting':
      return 'bg-amber-400 animate-pulse'
    case 'error':
      return 'bg-rose-500'
    default:
      return 'bg-slate-500'
  }
})

watch(scaleViewport, (val) => {
  if (rfb) {
    rfb.scaleViewport = val
  }
})

watch(viewOnly, (val) => {
  if (viewOnlyLocked.value && !val) {
    viewOnly.value = true
    return
  }
  if (rfb) {
    rfb.viewOnly = val
  }
})

watch(viewOnlyLocked, (locked) => {
  if (locked) {
    viewOnly.value = true
    if (rfb) {
      rfb.viewOnly = true
    }
  }
})

watch(qualityPreset, (key) => {
  if (rfb) {
    const preset = QUALITY_PRESETS[key]
    rfb.qualityLevel = preset.quality
    rfb.compressionLevel = preset.compression
  }
})

watch(
  hideTouchCursor,
  (hidden) => {
    if (typeof document !== 'undefined') {
      document.documentElement.classList.toggle('vnc-hide-cursor', hidden)
    }
    if (rfb) {
      rfb.showDotCursor = !hidden
    }
  },
  { immediate: true },
)

function handlePointerInput(e: PointerEvent) {
  if (e.pointerType === 'touch') {
    hideTouchCursor.value = true
  } else if (e.pointerType === 'mouse') {
    hideTouchCursor.value = false
  }
}

function handleFullscreenChange() {
  const fs = Boolean(document.fullscreenElement)
  isFullscreen.value = fs
  barHidden.value = fs || isMobileLandscape.value
  if (fs) {
    mobileMenuOpen.value = false
  }
}

function handleLandscapeChange() {
  const nextLandscape = Boolean(landscapeMq?.matches)
  const changed = nextLandscape !== isMobileLandscape.value
  isMobileLandscape.value = nextLandscape
  if (!changed) return

  if (nextLandscape) {
    barHidden.value = true
    mobileMenuOpen.value = false
    // Browsers normally require a user tap for requestFullscreen(); attempt silently and fall back to the one-tap pill.
    if (!document.fullscreenElement && document.documentElement.requestFullscreen) {
      void document.documentElement.requestFullscreen().catch(() => {
        // Blocked without user gesture; one-tap Fullscreen button stays available beside the top-left tab.
      })
    }
  } else {
    if (document.fullscreenElement) {
      void document.exitFullscreen().catch(() => {})
    }
    barHidden.value = false
  }
}

function handleDocumentClick(e: MouseEvent) {
  if (!mobileMenuOpen.value) return
  if (mobileMenuRef.value && !mobileMenuRef.value.contains(e.target as Node)) {
    mobileMenuOpen.value = false
  }
}

function trapFocusIn(container: HTMLElement | null, e: KeyboardEvent) {
  if (!container) return
  const focusables = Array.from(
    container.querySelectorAll<HTMLElement>(
      'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
    ),
  )
  if (focusables.length === 0) return
  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault()
    first.focus()
  }
}

function handleDocumentKeydown(e: KeyboardEvent) {
  if (authPromptVisible.value) {
    if (e.key === 'Escape') {
      e.preventDefault()
      cancelCredentials()
      return
    }
    if (e.key === 'Tab') {
      trapFocusIn(authModalRef.value, e)
      return
    }
  }
  if (idleWarnVisible.value && e.key === 'Tab') {
    trapFocusIn(idleModalRef.value, e)
    return
  }
  if (e.key === 'Escape' && mobileMenuOpen.value) {
    mobileMenuOpen.value = false
  }
}

function clearAuthPrompt() {
  authPromptVisible.value = false
  authNeedUsername.value = false
  authUsername.value = ''
  authPassword.value = ''
}

function disconnect() {
  clearAuthPrompt()
  clearIdleWatch()
  if (rfb) {
    try {
      rfb.disconnect()
    } catch {
      // ignore disconnect errors during teardown
    }
    rfb = null
  }
  if (status.value === 'connected' || status.value === 'connecting') {
    status.value = 'disconnected'
    statusMsg.value = t('operator.vncSession.status.disconnected')
  }
}

async function initAndConnect() {
  status.value = 'connecting'
  statusMsg.value = t('operator.vncSession.status.loadingVncEndpoint')
  try {
    const res = await apiRequest<{ targets: VncTarget[] }>(`/api/v1/vnc/sites/${siteId.value}/targets`)
    const found = (res.targets || []).find((entry) => entry.id === targetId.value) ?? null
    if (!found) {
      status.value = 'error'
      statusMsg.value = t('operator.vncSession.status.endpointNotFound')
      return
    }
    target.value = found
    if (found.viewOnly) {
      viewOnly.value = true
    }
    document.title = `${found.name} - WebVNC`
    await connect()
  } catch (err) {
    status.value = 'error'
    statusMsg.value = err instanceof Error ? err.message : t('operator.vncSession.status.loadEndpointFailed')
  }
}

async function connect() {
  if (!targetId.value) return
  disconnect()
  lastSecurityError = ''
  status.value = 'connecting'
  statusMsg.value = t('operator.vncSession.status.requestingTicket')
  try {
    const ticketRes = await apiRequest<{
      ticket: string
      expiresAt: string
      sessionId: string
      idleTimeoutSeconds: number
    }>(
      `/api/v1/vnc/sites/${siteId.value}/ws-ticket`,
      {
        method: 'POST',
        body: JSON.stringify({ targetId: targetId.value }),
      },
    )

    await nextTick()
    if (!screenHost.value) {
      throw new Error(t('operator.vncSession.status.containerNotMounted'))
    }
    screenHost.value.innerHTML = ''

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const wsUrl = `${proto}//${window.location.host}/api/v1/vnc/stream?ticket=${encodeURIComponent(ticketRes.ticket)}`

    const preset = QUALITY_PRESETS[qualityPreset.value]
    const hasSavedPassword = Boolean(target.value?.hasPassword)

    rfb = new RFB(screenHost.value, wsUrl, { wsProtocols: ['binary'] })
    rfb.scaleViewport = scaleViewport.value
    rfb.resizeSession = false
    rfb.viewOnly = viewOnly.value
    rfb.showDotCursor = !hideTouchCursor.value
    rfb.background = '#020617'
    rfb.qualityLevel = preset.quality
    rfb.compressionLevel = preset.compression

    sessionId = ticketRes.sessionId
    rfb.addEventListener('connect', () => {
      clearAuthPrompt()
      scheduleIdleCheck(ticketRes.idleTimeoutSeconds)
      status.value = 'connected'
      statusMsg.value = hasSavedPassword
        ? t('operator.vncSession.status.connectedServerAuth')
        : t('operator.vncSession.status.connected')
      rfb?.focus()
    })

    rfb.addEventListener('credentialsrequired', (e) => {
      const types = Array.isArray(e.detail?.types) ? (e.detail.types as string[]) : ['password']
      authNeedUsername.value = types.includes('username')
      authUsername.value = ''
      authPassword.value = ''
      authPromptVisible.value = true
      statusMsg.value = t('operator.vncSession.status.passwordRequired')
      void nextTick(() => {
        if (authNeedUsername.value) {
          authUsernameInput.value?.focus()
        } else {
          authPasswordInput.value?.focus()
        }
      })
    })

    rfb.addEventListener('securityfailure', (e) => {
      clearAuthPrompt()
      const reason = String(e.detail?.reason || t('operator.vncSession.status.authFailed'))
      lastSecurityError = reason
      status.value = 'error'
      statusMsg.value = reason
    })

    rfb.addEventListener('disconnect', (e) => {
      clearAuthPrompt()
      const closedIdle = idleWarnVisible.value
      clearIdleWatch()
      const clean = Boolean(e.detail?.clean)
      if (closedIdle) {
        status.value = 'disconnected'
        statusMsg.value = t('operator.vncSession.status.closedIdle')
      } else if (lastSecurityError) {
        status.value = 'error'
        statusMsg.value = lastSecurityError
      } else {
        status.value = clean ? 'disconnected' : 'error'
        statusMsg.value = clean
          ? t('operator.vncSession.status.sessionClosed')
          : t('operator.vncSession.status.disconnectedUnexpectedly')
      }
      rfb = null
    })
  } catch (err) {
    status.value = 'error'
    statusMsg.value = err instanceof Error ? err.message : t('operator.vncSession.status.startFailed')
  }
}

function submitCredentials() {
  if (!rfb) return
  const creds: { password?: string; username?: string } = { password: authPassword.value }
  if (authNeedUsername.value) {
    creds.username = authUsername.value
  }
  rfb.sendCredentials(creds)
  authPromptVisible.value = false
  authPassword.value = ''
  statusMsg.value = t('operator.vncSession.status.authenticating')
}

function cancelCredentials() {
  disconnect()
  status.value = 'disconnected'
  statusMsg.value = t('operator.vncSession.status.connectionCancelled')
}

function sendCtrlAltDel() {
  rfb?.sendCtrlAltDel()
}

function toggleFullscreen() {
  if (document.fullscreenElement) {
    void document.exitFullscreen()
  } else {
    // Fullscreen documentElement so noVNC's document.body fallback cursor canvas stays visible.
    void document.documentElement.requestFullscreen()
  }
}

onMounted(() => {
  document.addEventListener('fullscreenchange', handleFullscreenChange)
  document.addEventListener('click', handleDocumentClick)
  document.addEventListener('keydown', handleDocumentKeydown)
  document.addEventListener('pointerdown', handlePointerInput, { passive: true })
  document.addEventListener('pointermove', handlePointerInput, { passive: true })
  if (typeof window !== 'undefined' && window.matchMedia) {
    landscapeMq = window.matchMedia('(orientation: landscape) and (pointer: coarse) and (max-height: 540px)')
    isMobileLandscape.value = landscapeMq.matches
    if (landscapeMq.matches) {
      barHidden.value = true
    }
    landscapeMq.addEventListener('change', handleLandscapeChange)
  }
  void initAndConnect()
})

onUnmounted(() => {
  document.removeEventListener('fullscreenchange', handleFullscreenChange)
  document.removeEventListener('click', handleDocumentClick)
  document.removeEventListener('keydown', handleDocumentKeydown)
  document.removeEventListener('pointerdown', handlePointerInput)
  document.removeEventListener('pointermove', handlePointerInput)
  landscapeMq?.removeEventListener('change', handleLandscapeChange)
  document.documentElement.classList.remove('vnc-hide-cursor')
  if (document.fullscreenElement) {
    void document.exitFullscreen()
  }
  disconnect()
})
</script>

<template>
  <div class="relative flex h-dvh w-full flex-col overflow-hidden bg-slate-950 text-slate-100">
    <span class="sr-only" role="status" aria-live="polite">{{ statusMsg }}</span>

    <!-- Dedicated Session Control Bar (hidable manually and auto-hidden in fullscreen) -->
    <header
      v-if="!barHidden"
      class="safe-top safe-x z-30 shrink-0 border-b border-slate-800 bg-slate-900/95 backdrop-blur-xs"
      :class="isFullscreen ? 'absolute inset-x-0 top-0 shadow-xl' : 'relative'"
    >
      <div class="flex min-h-12 items-center justify-between gap-2 px-3 py-1 sm:gap-3 sm:px-4 sm:py-0">
        <div class="flex min-w-0 items-center gap-2 sm:gap-2.5">
          <button
            type="button"
            :title="t('operator.vncSession.controls.hideTopBar')"
            :aria-label="t('operator.vncSession.controls.hideTopBar')"
            class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-slate-700 bg-slate-800 text-slate-300 transition hover:bg-slate-700 hover:text-white sm:h-8 sm:w-8"
            @click="barHidden = true; mobileMenuOpen = false"
          >
            <ChevronUp class="h-4 w-4" aria-hidden="true" />
          </button>
          <Monitor class="hidden h-4 w-4 shrink-0 text-emerald-400 sm:block" aria-hidden="true" />
          <span class="h-2.5 w-2.5 shrink-0 rounded-full sm:h-2 sm:w-2" :class="statusDotClass" :title="statusMsg" aria-hidden="true" />
          <div class="flex min-w-0 items-baseline gap-2">
            <h1 class="truncate text-sm font-semibold leading-none text-white">
              {{ target?.name || t('operator.vncSession.defaultTitle') }}
            </h1>
            <span v-if="target?.host" class="hidden truncate font-mono text-xs text-slate-400 xl:inline">
              {{ target.host }}:{{ target.port }}
            </span>
          </div>
          <span
            v-if="statusMsg"
            class="hidden max-w-[220px] truncate rounded-md px-2 py-0.5 text-[11px] sm:inline"
            :class="
              status === 'error'
                ? 'bg-rose-500/15 text-rose-200'
                : status === 'connected'
                  ? 'bg-emerald-500/15 text-emerald-200'
                  : 'bg-slate-800 text-slate-300'
            "
          >
            {{ statusMsg }}
          </span>
        </div>

        <!-- Quality Selector & Extra Controls -->
        <div class="flex shrink-0 items-center gap-1.5 text-xs sm:gap-2">
          <!-- Desktop inline controls (xl+ keeps Hungarian labels uncrowded) -->
          <div class="hidden items-center gap-2 xl:flex">
            <CustomSelect
              v-model="qualityPreset"
              :options="qualityPresetOptions"
              size="sm"
              :aria-label="t('operator.vncSession.quality.aria')"
              class="w-32"
            />

            <button
              type="button"
              :aria-pressed="scaleViewport"
              class="inline-flex h-8 items-center gap-1 rounded-md border px-2.5 text-xs leading-none transition"
              :class="
                scaleViewport
                  ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200'
                  : 'border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700'
              "
              :title="t('operator.vncSession.controls.scalingTooltip')"
              @click="scaleViewport = !scaleViewport"
            >
              <Scan class="h-3.5 w-3.5" aria-hidden="true" />
              {{ scaleViewport ? t('operator.vncSession.controls.fit') : t('operator.vncSession.controls.native') }}
            </button>

            <span
              v-if="viewOnlyLocked"
              class="inline-flex h-8 items-center gap-1 rounded-md border border-amber-500/40 bg-amber-500/15 px-2.5 text-xs leading-none text-amber-200"
              :title="t('operator.vncSession.controls.readOnlyLockedTooltip')"
            >
              <Eye class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('operator.vncSession.controls.readOnly') }}
            </span>

            <button
              v-else
              type="button"
              :aria-pressed="viewOnly"
              class="inline-flex h-8 items-center gap-1 rounded-md border px-2.5 text-xs leading-none transition"
              :class="
                viewOnly
                  ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                  : 'border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700'
              "
              :title="t('operator.vncSession.controls.viewOnlyTooltip')"
              @click="viewOnly = !viewOnly"
            >
              <Eye v-if="viewOnly" class="h-3.5 w-3.5" aria-hidden="true" />
              <EyeOff v-else class="h-3.5 w-3.5" aria-hidden="true" />
              {{ viewOnly ? t('operator.vncSession.controls.viewOnly') : t('operator.vncSession.controls.interactive') }}
            </button>

            <button
              v-if="!viewOnlyLocked"
              type="button"
              :disabled="status !== 'connected' || viewOnly"
              class="inline-flex h-8 items-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2.5 leading-none text-slate-200 transition hover:bg-slate-700 disabled:opacity-40"
              :title="t('operator.vncSession.controls.sendCtrlAltDelTooltip')"
              @click="sendCtrlAltDel"
            >
              <Terminal class="h-3.5 w-3.5" aria-hidden="true" />
              Ctrl+Alt+Del
            </button>

            <button
              type="button"
              class="inline-flex h-8 items-center gap-1 rounded-md border border-slate-700 bg-slate-800 px-2.5 leading-none text-slate-200 transition hover:bg-slate-700"
              @click="toggleFullscreen"
            >
              <Minimize2 v-if="isFullscreen" class="h-3.5 w-3.5" aria-hidden="true" />
              <Maximize2 v-else class="h-3.5 w-3.5" aria-hidden="true" />
              {{ isFullscreen ? t('operator.vncSession.controls.exit') : t('operator.vncSession.controls.fullscreen') }}
            </button>
          </div>

          <!-- Compact mobile / tablet / laptop options menu (< xl) -->
          <div ref="mobileMenuRef" class="relative xl:hidden">
            <button
              type="button"
              class="inline-flex h-10 items-center gap-1.5 rounded-md border border-slate-700 bg-slate-800 px-3 text-xs leading-none text-slate-200 transition hover:bg-slate-700 sm:h-8 sm:px-2.5"
              aria-haspopup="true"
              :aria-expanded="mobileMenuOpen"
              @click.stop="mobileMenuOpen = !mobileMenuOpen"
            >
              <SlidersHorizontal class="h-3.5 w-3.5" aria-hidden="true" />
              {{ t('operator.vncSession.controls.options') }}
            </button>

            <div
              v-if="mobileMenuOpen"
              class="absolute right-0 top-full z-40 mt-1.5 max-h-[calc(100dvh-4.5rem)] w-60 overflow-y-auto rounded-xl border border-slate-700 bg-slate-900 p-2.5 shadow-2xl space-y-2"
            >
              <div v-if="target?.host" class="border-b border-slate-800 px-1 pb-2 font-mono text-[11px] text-slate-400">
                <p class="truncate">{{ target.host }}:{{ target.port }}</p>
                <p v-if="statusMsg" class="mt-0.5 truncate sm:hidden">{{ statusMsg }}</p>
              </div>

              <div>
                <p class="block px-1 pb-1 text-[11px] font-medium text-slate-400">
                  {{ t('operator.vncSession.quality.label') }}
                </p>
                <CustomSelect
                  v-model="qualityPreset"
                  :options="qualityPresetOptions"
                  size="sm"
                  :aria-label="t('operator.vncSession.quality.aria')"
                />
              </div>

              <div class="border-t border-slate-800 pt-2 space-y-1">
                <button
                  type="button"
                  :aria-pressed="scaleViewport"
                  class="flex min-h-10 w-full items-center justify-between rounded-md px-2.5 py-2 text-left text-xs text-slate-200 transition hover:bg-slate-800 sm:min-h-8"
                  @click="scaleViewport = !scaleViewport"
                >
                  <span class="inline-flex items-center gap-2">
                    <Scan class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                    {{ t('operator.vncSession.controls.scaling') }}
                  </span>
                  <span class="font-medium text-emerald-300">
                    {{ scaleViewport ? t('operator.vncSession.controls.fit') : t('operator.vncSession.controls.native') }}
                  </span>
                </button>

                <div
                  v-if="viewOnlyLocked"
                  class="flex min-h-10 w-full items-center justify-between rounded-md px-2.5 py-2 text-xs text-amber-300 sm:min-h-8"
                >
                  <span class="inline-flex items-center gap-2">
                    <Eye class="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
                    {{ t('operator.vncSession.controls.inputMode') }}
                  </span>
                  <span class="font-medium">{{ t('operator.vncSession.controls.readOnly') }}</span>
                </div>

                <button
                  v-else
                  type="button"
                  :aria-pressed="viewOnly"
                  class="flex min-h-10 w-full items-center justify-between rounded-md px-2.5 py-2 text-left text-xs text-slate-200 transition hover:bg-slate-800 sm:min-h-8"
                  @click="viewOnly = !viewOnly"
                >
                  <span class="inline-flex items-center gap-2">
                    <Eye v-if="viewOnly" class="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
                    <EyeOff v-else class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                    {{ t('operator.vncSession.controls.inputMode') }}
                  </span>
                  <span class="font-medium" :class="viewOnly ? 'text-amber-300' : 'text-slate-300'">
                    {{ viewOnly ? t('operator.vncSession.controls.viewOnly') : t('operator.vncSession.controls.interactive') }}
                  </span>
                </button>

                <button
                  v-if="!viewOnlyLocked"
                  type="button"
                  :disabled="status !== 'connected' || viewOnly"
                  class="flex min-h-10 w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs text-slate-200 transition hover:bg-slate-800 disabled:opacity-40 sm:min-h-8"
                  @click="sendCtrlAltDel(); mobileMenuOpen = false"
                >
                  <Terminal class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                  {{ t('operator.vncSession.controls.sendCtrlAltDel') }}
                </button>

                <button
                  type="button"
                  class="flex min-h-10 w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs text-slate-200 transition hover:bg-slate-800 sm:min-h-8"
                  @click="toggleFullscreen(); mobileMenuOpen = false"
                >
                  <Minimize2 v-if="isFullscreen" class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                  <Maximize2 v-else class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                  {{ isFullscreen ? t('operator.vncSession.controls.exitFullscreen') : t('operator.vncSession.controls.fullscreen') }}
                </button>
              </div>
            </div>
          </div>

          <button
            v-if="status === 'connected' || status === 'connecting'"
            type="button"
            :title="t('operator.vncSession.controls.disconnect')"
            :aria-label="t('operator.vncSession.controls.disconnect')"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-md bg-rose-600 px-2.5 font-semibold leading-none text-white transition hover:bg-rose-500 sm:h-8 sm:min-w-0"
            @click="disconnect"
          >
            <PowerOff class="h-4 w-4 sm:h-3.5 sm:w-3.5" aria-hidden="true" />
            <span class="hidden sm:inline">{{ t('operator.vncSession.controls.disconnect') }}</span>
          </button>

          <button
            v-else
            type="button"
            :title="t('operator.vncSession.controls.reconnect')"
            :aria-label="t('operator.vncSession.controls.reconnect')"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-md bg-emerald-500 px-2.5 font-semibold leading-none text-slate-950 transition hover:bg-emerald-400 sm:h-8 sm:min-w-0"
            @click="connect"
          >
            <Plug class="h-4 w-4 sm:h-3.5 sm:w-3.5" aria-hidden="true" />
            <span class="hidden sm:inline">{{ t('operator.vncSession.controls.reconnect') }}</span>
          </button>
        </div>
      </div>
    </header>

    <!-- Floating Top-Left Reveal Tab (safe-area aware so it never sits behind notch/status bar) -->
    <div
      v-if="barHidden"
      class="fixed z-30 flex items-center gap-1.5"
      style="top: env(safe-area-inset-top); left: max(0.5rem, env(safe-area-inset-left))"
    >
      <button
        type="button"
        :title="t('operator.vncSession.controls.showToolbar')"
        :aria-label="t('operator.vncSession.controls.showToolbar')"
        class="vnc-reveal-pill inline-flex h-10 items-center gap-1.5 rounded-b-xl border border-t-0 border-slate-700/90 bg-slate-900/90 px-3.5 text-xs font-medium leading-none text-slate-100 opacity-85 shadow-lg backdrop-blur-xs transition hover:opacity-100 active:opacity-100 sm:h-8 sm:px-3 sm:text-[11px]"
        @click="barHidden = false"
      >
        <span class="h-2 w-2 rounded-full" :class="statusDotClass" aria-hidden="true" />
        <ChevronDown class="h-3.5 w-3.5" aria-hidden="true" />
      </button>

      <button
        v-if="isMobileLandscape && !isFullscreen"
        type="button"
        :title="t('operator.vncSession.controls.enterFullscreen')"
        :aria-label="t('operator.vncSession.controls.enterFullscreen')"
        class="vnc-reveal-pill-accent inline-flex h-10 items-center gap-1.5 rounded-b-xl border border-t-0 border-emerald-500/50 bg-slate-900/90 px-3.5 text-xs font-medium leading-none text-emerald-300 opacity-90 shadow-lg backdrop-blur-xs transition hover:opacity-100 active:opacity-100 sm:h-8 sm:px-3 sm:text-[11px]"
        @click="toggleFullscreen"
      >
        <Maximize2 class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('operator.vncSession.controls.fullscreen') }}
      </button>
    </div>

    <!-- Full-Viewport RFB Canvas Stage (always dark framebuffer surface, even under light theme) -->
    <main class="vnc-stage vnc-stage-canvas safe-bottom safe-x relative z-0 flex-1 overflow-hidden">
      <div
        v-if="status === 'disconnected' || status === 'error'"
        role="status"
        class="vnc-stage-overlay absolute inset-0 z-10 flex flex-col items-center justify-center bg-slate-950/90 p-6 text-center"
      >
        <Monitor
          class="h-10 w-10"
          :class="status === 'error' ? 'text-rose-400' : 'vnc-overlay-icon text-slate-500'"
          aria-hidden="true"
        />
        <p class="vnc-overlay-title mt-3 text-sm font-semibold text-white">
          {{ status === 'error' ? t('operator.vncSession.overlay.connectionFailed') : t('operator.vncSession.overlay.sessionDisconnected') }}
        </p>
        <p class="vnc-overlay-muted mt-1 max-w-md text-xs text-slate-300">{{ statusMsg }}</p>
        <button
          type="button"
          class="mt-4 inline-flex min-h-10 items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 transition hover:bg-emerald-400 sm:min-h-9"
          @click="connect"
        >
          <Plug class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('operator.vncSession.controls.reconnect') }}
        </button>
      </div>

      <!-- Connection-time VNC Password Modal -->
      <div
        v-if="authPromptVisible"
        class="safe-top safe-bottom safe-x absolute inset-0 z-20 flex items-center justify-center bg-slate-950/85 backdrop-blur-xs"
      >
        <div class="w-full max-w-sm px-4">
          <form
            ref="authModalRef"
            role="dialog"
            aria-modal="true"
            aria-labelledby="vnc-auth-modal-title"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-xl border border-slate-700 bg-slate-900 p-5 shadow-2xl"
            @submit.prevent="submitCredentials"
          >
            <div class="flex items-center gap-2 text-sm font-semibold text-white">
              <KeyRound class="h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
              <h2 id="vnc-auth-modal-title">{{ t('operator.vncSession.authModal.title') }}</h2>
            </div>
            <p class="mt-1 text-xs leading-relaxed text-slate-400">
              {{ t('operator.vncSession.authModal.subtitle', { target: target?.name || t('operator.vncSession.authModal.fallbackTarget') }) }}
            </p>

            <div class="mt-4 space-y-3 overflow-y-auto">
              <div v-if="authNeedUsername">
                <label for="vnc-auth-username" class="block text-xs font-medium text-slate-300">
                  {{ t('operator.vncSession.authModal.username') }}
                </label>
                <input
                  id="vnc-auth-username"
                  ref="authUsernameInput"
                  v-model="authUsername"
                  type="text"
                  autocomplete="username"
                  required
                  class="mt-1 min-h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-emerald-500 sm:min-h-9 sm:text-xs"
                />
              </div>

              <div>
                <label for="vnc-auth-password" class="block text-xs font-medium text-slate-300">
                  {{ t('operator.vncSession.authModal.password') }}
                </label>
                <input
                  id="vnc-auth-password"
                  ref="authPasswordInput"
                  v-model="authPassword"
                  type="password"
                  autocomplete="current-password"
                  required
                  class="mt-1 min-h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-emerald-500 sm:min-h-9 sm:text-xs"
                />
              </div>
            </div>

            <div class="mt-5 flex justify-end gap-2">
              <button
                type="button"
                class="min-h-10 rounded-lg border border-slate-700 bg-slate-800 px-3.5 py-2 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:min-h-9"
                @click="cancelCredentials"
              >
                {{ t('common.actions.cancel') }}
              </button>
              <button
                type="submit"
                class="min-h-10 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 transition hover:bg-emerald-400 sm:min-h-9"
              >
                {{ t('operator.vncSession.authModal.authenticate') }}
              </button>
            </div>
          </form>
        </div>
      </div>

      <!-- Inactivity warning: the session closes when the countdown ends unless the user continues -->
      <div
        v-if="idleWarnVisible"
        class="safe-top safe-bottom safe-x absolute inset-0 z-20 flex items-center justify-center bg-slate-950/70 backdrop-blur-xs"
      >
        <div class="w-full max-w-sm px-4">
          <div
            ref="idleModalRef"
            role="alertdialog"
            aria-modal="true"
            aria-labelledby="vnc-idle-modal-title"
            aria-describedby="vnc-idle-modal-body"
            class="w-full rounded-xl border border-slate-700 bg-slate-900 p-5 shadow-2xl"
          >
            <div class="flex items-center gap-2 text-sm font-semibold text-white">
              <Timer class="h-4 w-4 shrink-0 text-amber-400" aria-hidden="true" />
              <h2 id="vnc-idle-modal-title">{{ t('operator.vncSession.idleModal.title') }}</h2>
            </div>
            <p id="vnc-idle-modal-body" class="mt-1.5 text-xs leading-relaxed text-slate-400">
              {{ t('operator.vncSession.idleModal.body', { seconds: idleSecondsLeft }) }}
            </p>
            <div class="mt-5 flex justify-end">
              <button
                ref="idleContinueBtn"
                type="button"
                class="min-h-10 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 transition hover:bg-emerald-400 sm:min-h-9"
                @click="continueSession"
              >
                {{ t('operator.vncSession.idleModal.continue') }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div ref="screenHost" class="h-full w-full" />
    </main>
  </div>
</template>
