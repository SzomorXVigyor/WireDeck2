import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { ApiError, apiRequest, configureApiAuth } from '../services/api'
import type { AuthResponse, User } from '../types/iam'
import { useAlarmStore } from './alarms'
import { useSiteStore } from './sites'
import { useWebviewStore } from './webview'

type AuthBroadcastMsg =
  | { type: 'session'; auth: AuthResponse; refreshedAt: number }
  | { type: 'logout' }

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const accessToken = ref<string | null>(null)
  const initialized = ref(false)
  const sessionDead = ref(false)

  const isAuthenticated = computed(() => !!accessToken.value && !!user.value)
  const isPlatformAdmin = computed(() => user.value?.isPlatformAdmin ?? false)

  let lastRefreshedAt = 0
  // Cross-tab BroadcastChannel keeps refreshed tokens and logouts aligned across open browser tabs.
  const channel: BroadcastChannel | null =
    typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('wiredeck-auth') : null

  function broadcast(msg: AuthBroadcastMsg) {
    try {
      channel?.postMessage(msg)
    } catch {
      // ignore closed/unsupported channel errors
    }
  }

  function applySession(res: AuthResponse, syncTabs = false) {
    const prevUserId = user.value?.id
    accessToken.value = res.accessToken
    user.value = res.user
    sessionDead.value = false
    lastRefreshedAt = Date.now()
    if (prevUserId && prevUserId !== res.user.id) {
      useSiteStore().reset()
      useAlarmStore().stopPolling()
      useWebviewStore().reset()
    }
    if (syncTabs) {
      broadcast({ type: 'session', auth: res, refreshedAt: lastRefreshedAt })
    }
  }

  function clearSession(syncTabs = false) {
    accessToken.value = null
    user.value = null
    useSiteStore().reset()
    useAlarmStore().stopPolling()
    useWebviewStore().reset()
    if (syncTabs) {
      broadcast({ type: 'logout' })
    }
  }

  if (channel) {
    channel.onmessage = (evt: MessageEvent<AuthBroadcastMsg>) => {
      const msg = evt.data
      if (!msg || typeof msg !== 'object') return
      if (msg.type === 'session' && msg.auth?.accessToken && msg.auth?.user) {
        applySession(msg.auth, false)
        lastRefreshedAt = msg.refreshedAt || Date.now()
      } else if (msg.type === 'logout') {
        sessionDead.value = true
        clearSession(false)
      }
    }
  }

  async function runRefreshNetwork(prevToken: string | null): Promise<string | null> {
    // If a sibling tab refreshed our session while we waited on the Web Lock, reuse it directly.
    if (accessToken.value && accessToken.value !== prevToken && Date.now() - lastRefreshedAt < 5000) {
      return accessToken.value
    }
    if (sessionDead.value && initialized.value) {
      return null
    }
    try {
      const res = await apiRequest<AuthResponse>('/api/v1/iam/auth/refresh', {
        method: 'POST',
        skipAuth: true,
      })
      applySession(res, true)
      return res.accessToken
    } catch (err) {
      // Only wipe the session on definitive auth rejection (401/403); preserve state on 429/5xx/offline blips.
      if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
        sessionDead.value = true
        clearSession(true)
      }
      return null
    }
  }

  // Serializes refresh calls across tabs via Web Locks so rotating wd2_refresh cookies never trigger reuse-family revocation.
  async function refresh(): Promise<string | null> {
    if (sessionDead.value && initialized.value) {
      return null
    }
    const prevToken = accessToken.value
    const locks = typeof navigator !== 'undefined' ? navigator.locks : undefined
    if (locks && typeof locks.request === 'function') {
      return locks.request('wiredeck-auth-refresh', () => runRefreshNetwork(prevToken))
    }
    return runRefreshNetwork(prevToken)
  }

  configureApiAuth(
    () => accessToken.value,
    refresh,
    () => sessionDead.value && initialized.value,
  )

  async function init() {
    if (initialized.value) return
    await refresh()
    initialized.value = true
  }

  async function login(email: string, password: string) {
    const res = await apiRequest<AuthResponse>('/api/v1/iam/auth/login', {
      method: 'POST',
      skipAuth: true,
      body: JSON.stringify({ email, password }),
    })
    applySession(res, true)
  }

  async function verifyToken(
    token: string,
    type: 'INVITE' | 'PASSWORD_RESET',
  ): Promise<{ valid: boolean; reason?: string; email?: string }> {
    return apiRequest<{ valid: boolean; reason?: string; email?: string }>('/api/v1/iam/auth/verify-token', {
      method: 'POST',
      skipAuth: true,
      body: JSON.stringify({ token, type }),
    })
  }

  async function acceptInvite(token: string, password: string, acceptedLegal = false) {
    await apiRequest<void>('/api/v1/iam/auth/accept-invite', {
      method: 'POST',
      skipAuth: true,
      body: JSON.stringify({ token, password, acceptedLegal }),
    })
  }

  async function changePassword(currentPassword: string, newPassword: string) {
    await apiRequest<void>('/api/v1/iam/me/change-password', {
      method: 'POST',
      body: JSON.stringify({ currentPassword, newPassword }),
    })
    sessionDead.value = true
    clearSession(true)
  }

  async function deleteOwnAccount(currentPassword: string) {
    await apiRequest<void>('/api/v1/iam/me/delete', {
      method: 'POST',
      body: JSON.stringify({ currentPassword }),
    })
    sessionDead.value = true
    clearSession(true)
  }

  async function forgotPassword(email: string) {
    await apiRequest<void>('/api/v1/iam/auth/forgot-password', {
      method: 'POST',
      skipAuth: true,
      body: JSON.stringify({ email }),
    })
  }

  async function resetPassword(token: string, newPassword: string) {
    await apiRequest<void>('/api/v1/iam/auth/reset-password', {
      method: 'POST',
      skipAuth: true,
      body: JSON.stringify({ token, newPassword }),
    })
  }

  async function logout() {
    try {
      await apiRequest<void>('/api/v1/iam/auth/logout', { method: 'POST', skipAuth: true })
    } catch {
      // Always clear local session even if server logout fails offline
    } finally {
      sessionDead.value = true
      clearSession(true)
    }
  }

  async function logoutAllDevices() {
    await apiRequest<void>('/api/v1/iam/me/logout-all', { method: 'POST' })
    sessionDead.value = true
    clearSession(true)
  }

  return {
    user,
    accessToken,
    initialized,
    sessionDead,
    isAuthenticated,
    isPlatformAdmin,
    init,
    login,
    refresh,
    verifyToken,
    acceptInvite,
    changePassword,
    deleteOwnAccount,
    forgotPassword,
    resetPassword,
    logout,
    logoutAllDevices,
  }
})
