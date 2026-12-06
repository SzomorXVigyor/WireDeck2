<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, RefreshCw, Router, Search, X } from 'lucide-vue-next'
import { apiRequest, formatErrorMessage } from '../services/api'
import { useToastStore } from '../stores/toast'
import { formatBytes, formatDateTime } from '../utils/format'
import type { RouterInfo, VpnPeer } from '../types/iam'
import ConfirmActionModal from './ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from './CustomSelect.vue'

const { t } = useI18n()

const props = defineProps<{
  siteId: string
  peer: VpnPeer | null
}>()

const emit = defineEmits<{
  close: []
}>()

const toast = useToastStore()

const info = ref<RouterInfo | null>(null)
const errorText = ref('')
const loading = ref(false)
const checking = ref(false)
const installing = ref(false)
const settingChannel = ref(false)
const confirmInstall = ref(false)
const installStartedAt = ref('')

const busy = computed(() => loading.value || checking.value || installing.value || settingChannel.value)

// Mirrors core-iam service.RouterUpdateChannels. long-term is what the generated script sets.
const SELECTABLE_CHANNELS = ['long-term', 'stable']
const channelOptions = computed<SelectOption[]>(() => {
  const options: SelectOption[] = SELECTABLE_CHANNELS.map((c) => ({ value: c, label: c }))
  // A router put on another channel by hand (testing, development) still shows it, but it cannot be picked here.
  const current = info.value?.channel
  if (current && !SELECTABLE_CHANNELS.includes(current)) options.push({ value: current, label: current, disabled: true })
  return options
})
const basePath = computed(() =>
  props.peer ? `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${props.peer.id}/router` : '',
)

// Bumped whenever the dialog switches router, so a slow answer for the previous one is dropped.
let seq = 0

async function run(flag: typeof loading, request: () => Promise<RouterInfo>, failTitle: string) {
  if (!props.peer || busy.value) return
  const current = seq
  flag.value = true
  errorText.value = ''
  try {
    const res = await request()
    if (current === seq) info.value = res
  } catch (err) {
    if (current === seq) errorText.value = formatErrorMessage(err, failTitle)
  } finally {
    if (current === seq) flag.value = false
  }
}

function refresh() {
  return run(loading, () => apiRequest<RouterInfo>(basePath.value), t('platformAdmin.routerInfo.errors.readFailed'))
}

function checkUpdates() {
  return run(
    checking,
    () => apiRequest<RouterInfo>(`${basePath.value}/check-updates`, { method: 'POST' }),
    t('platformAdmin.routerInfo.errors.checkFailed'),
  )
}

// Changing the channel also makes the router look up that channel's latest version.
function setChannel(channel: string) {
  if (channel === info.value?.channel) return
  return run(
    settingChannel,
    () =>
      apiRequest<RouterInfo>(`${basePath.value}/update-channel`, {
        method: 'PUT',
        body: JSON.stringify({ channel }),
      }),
    t('platformAdmin.routerInfo.errors.channelFailed'),
  )
}

async function installUpdate() {
  if (!props.peer || installing.value) return
  const current = seq
  installing.value = true
  errorText.value = ''
  try {
    await apiRequest<void>(`${basePath.value}/install-update`, { method: 'POST' })
    if (current !== seq) return
    confirmInstall.value = false
    installStartedAt.value = formatDateTime(new Date().toISOString())
    toast.success(
      isDowngrade.value
        ? t('platformAdmin.routerInfo.toast.downgradeStarted', { name: props.peer.name })
        : t('platformAdmin.routerInfo.toast.updateStarted', { name: props.peer.name }),
    )
  } catch (err) {
    if (current !== seq) return
    confirmInstall.value = false
    errorText.value = formatErrorMessage(err, t('platformAdmin.routerInfo.errors.installFailed'))
  } finally {
    if (current === seq) installing.value = false
  }
}

watch(
  () => props.peer?.id,
  (id) => {
    seq += 1
    info.value = null
    errorText.value = ''
    loading.value = false
    checking.value = false
    installing.value = false
    settingChannel.value = false
    confirmInstall.value = false
    installStartedAt.value = ''
    if (id) void refresh()
  },
  { immediate: true },
)

const isDowngrade = computed(() => Boolean(info.value?.updateIsDowngrade))

const installConfirm = computed(() => {
  const from = info.value?.installedVersion ?? ''
  const to = info.value?.latestVersion ?? ''
  if (isDowngrade.value) {
    return {
      title: t('platformAdmin.routerInfo.confirm.downgradeTitle'),
      description: t('platformAdmin.routerInfo.confirm.downgradeDesc', {
        from,
        to,
        channel: info.value?.channel ?? '',
      }),
      label: t('platformAdmin.routerInfo.confirm.downgradeAction'),
      tone: 'danger' as const,
    }
  }
  return {
    title: t('platformAdmin.routerInfo.confirm.updateTitle'),
    description: t('platformAdmin.routerInfo.confirm.updateDesc', { to }),
    label: t('platformAdmin.routerInfo.confirm.updateAction'),
    tone: 'warning' as const,
  }
})

const updateBadge = computed(() => {
  if (!info.value) return null
  if (info.value.updateIsDowngrade) {
    return { label: t('platformAdmin.routerInfo.badge.downgrade'), cls: 'border-rose-500/40 bg-rose-500/10 text-rose-200' }
  }
  if (info.value.updateAvailable) {
    return { label: t('platformAdmin.routerInfo.badge.update'), cls: 'border-amber-500/40 bg-amber-500/15 text-amber-200' }
  }
  if (info.value.latestVersion) {
    return { label: t('platformAdmin.routerInfo.badge.upToDate'), cls: 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200' }
  }
  return { label: t('platformAdmin.routerInfo.badge.notChecked'), cls: 'border-slate-600 bg-slate-800 text-slate-300' }
})

const rows = computed(() => {
  const i = info.value
  if (!i) return []
  const storage =
    i.totalHddSpace > 0
      ? t('platformAdmin.routerInfo.storageFreeOf', {
          free: formatBytes(i.freeHddSpace),
          total: formatBytes(i.totalHddSpace),
        })
      : '-'
  return [
    { key: 'identity', label: t('platformAdmin.routerInfo.fields.identity'), value: i.identity || '-' },
    { key: 'version', label: t('platformAdmin.routerInfo.fields.version'), value: i.version || i.installedVersion || '-' },
    { key: 'board', label: t('platformAdmin.routerInfo.fields.board'), value: i.boardName || '-' },
    { key: 'architecture', label: t('platformAdmin.routerInfo.fields.architecture'), value: i.architecture || '-' },
    { key: 'uptime', label: t('platformAdmin.routerInfo.fields.uptime'), value: i.uptime || '-' },
    { key: 'storage', label: t('platformAdmin.routerInfo.fields.storage'), value: storage },
    { key: 'channel', label: t('platformAdmin.routerInfo.fields.channel'), value: i.channel || 'long-term', isChannel: true },
    { key: 'latestVersion', label: t('platformAdmin.routerInfo.fields.latestVersion'), value: i.latestVersion || '-' },
    { key: 'updateStatus', label: t('platformAdmin.routerInfo.fields.updateStatus'), value: i.updateStatus || '-' },
  ]
})

function onKeydown(e: KeyboardEvent) {
  // The install confirmation and an open channel menu (CustomSelect renders role=listbox only
  // while open) handle their own Escape; do not close the dialog together with them.
  if (e.key !== 'Escape' || !props.peer || confirmInstall.value) return
  if (document.querySelector('[role="listbox"]')) return
  emit('close')
}

// Capture phase: this must run before the confirmation's own (bubble) listener clears
// confirmInstall, otherwise one Escape would close the confirmation and the dialog together.
onMounted(() => document.addEventListener('keydown', onKeydown, true))
onUnmounted(() => document.removeEventListener('keydown', onKeydown, true))
</script>

<template>
  <Teleport to="body">
    <div
      v-if="peer"
      role="dialog"
      aria-modal="true"
      aria-labelledby="router-info-title"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <div class="flex max-h-[90dvh] w-full max-w-lg flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl">
        <div class="flex items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div class="flex min-w-0 items-center gap-2.5">
            <Router class="h-4 w-4 shrink-0 text-indigo-400" />
            <div class="min-w-0">
              <h2 id="router-info-title" class="truncate text-sm font-semibold text-white">{{ peer.name }}</h2>
              <p class="truncate font-mono text-[11px] text-slate-400">
                {{ t('platformAdmin.routerInfo.subtitle', { ip: peer.assignedIp }) }}
              </p>
            </div>
          </div>
          <button
            type="button"
            :aria-label="t('platformAdmin.routerInfo.closeAria')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="flex-1 space-y-4 overflow-y-auto p-5">
          <div
            v-if="errorText"
            role="alert"
            class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs leading-relaxed text-rose-200"
          >
            {{ errorText }}
          </div>

          <div
            v-if="installStartedAt"
            class="rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 py-2.5 text-xs leading-relaxed text-amber-200"
          >
            {{ t('platformAdmin.routerInfo.installStartedBanner', { time: installStartedAt }) }}
          </div>

          <p v-if="loading && !info" class="py-6 text-center text-xs text-slate-400">
            {{ t('platformAdmin.routerInfo.reading') }}
          </p>

          <template v-if="info">
            <div v-if="updateBadge" class="flex items-center gap-2">
              <span class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-[11px] font-medium" :class="updateBadge.cls">
                {{ updateBadge.label }}
              </span>
              <span v-if="info.updateAvailable" class="truncate font-mono text-[11px] text-slate-400">
                {{ info.installedVersion }} -> {{ info.latestVersion }}
              </span>
            </div>

            <dl class="divide-y divide-slate-800 rounded-xl border border-slate-800 bg-slate-950/60">
              <div v-for="row in rows" :key="row.key" class="flex items-start justify-between gap-4 px-3.5 py-2">
                <dt class="shrink-0 text-xs text-slate-400" :class="{ 'pt-1.5': row.isChannel }">{{ row.label }}</dt>
                <dd v-if="row.isChannel" class="w-40 shrink-0">
                  <CustomSelect
                    :model-value="row.value"
                    :options="channelOptions"
                    :disabled="busy || Boolean(installStartedAt)"
                    size="sm"
                    :aria-label="t('platformAdmin.routerInfo.fields.channel')"
                    :menu-min-width="260"
                    @change="setChannel"
                  />
                </dd>
                <dd v-else class="min-w-0 break-words text-right font-mono text-xs text-slate-100">{{ row.value }}</dd>
              </div>
            </dl>
          </template>
        </div>

        <div class="flex flex-col-reverse gap-2 border-t border-slate-800 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-end sm:px-5">
          <button
            type="button"
            class="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-50 sm:w-auto"
            :disabled="busy"
            @click="refresh"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
            {{ t('common.actions.refresh') }}
          </button>
          <button
            type="button"
            class="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-50 sm:w-auto"
            :disabled="busy || !info"
            @click="checkUpdates"
          >
            <Search class="h-3.5 w-3.5" :class="{ 'animate-pulse': checking }" />
            {{ checking ? t('platformAdmin.routerInfo.actions.checking') : t('platformAdmin.routerInfo.actions.checkUpdates') }}
          </button>
          <button
            type="button"
            class="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-50 sm:w-auto"
            :disabled="busy || !info?.updateAvailable || Boolean(installStartedAt)"
            :title="info?.updateAvailable ? t('platformAdmin.routerInfo.actions.installTitleAvailable') : t('platformAdmin.routerInfo.actions.installTitleNone')"
            @click="confirmInstall = true"
          >
            <Download class="h-3.5 w-3.5" />
            {{ isDowngrade ? t('platformAdmin.routerInfo.actions.installDowngrade') : t('platformAdmin.routerInfo.actions.installUpdate') }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>

  <!-- Mounted after the dialog so it stacks above it (both use z-50). -->
  <ConfirmActionModal
    :open="confirmInstall"
    :title="installConfirm.title"
    :item-name="peer?.name"
    :description="installConfirm.description"
    :confirm-label="installConfirm.label"
    :tone="installConfirm.tone"
    :busy="installing"
    @close="confirmInstall = false"
    @confirm="installUpdate"
  />
</template>
