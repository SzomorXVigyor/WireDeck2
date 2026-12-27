<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, RefreshCw, Router, Search } from 'lucide-vue-next'
import { apiRequest, formatErrorMessage } from '../services/api'
import { useToastStore } from '../stores/toast'
import { formatBytes, formatDateTime } from '../utils/format'
import type { RouterInfo, VpnPeer } from '../types/iam'
import BaseModal from './BaseModal.vue'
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
    return { label: t('platformAdmin.routerInfo.badge.downgrade'), cls: 'text-rose-200' }
  }
  if (info.value.updateAvailable) {
    return { label: t('platformAdmin.routerInfo.badge.update'), cls: 'text-amber-200' }
  }
  if (info.value.latestVersion) {
    return { label: t('platformAdmin.routerInfo.badge.upToDate'), cls: 'text-emerald-200' }
  }
  return { label: t('platformAdmin.routerInfo.badge.notChecked'), cls: 'text-slate-300' }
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
</script>

<template>
  <BaseModal
    :open="Boolean(peer)"
    :title="peer?.name ?? ''"
    :close-aria-label="t('platformAdmin.routerInfo.closeAria')"
    @close="emit('close')"
  >
    <template #header-icon>
      <Router class="h-4 w-4 shrink-0 text-indigo-400" aria-hidden="true" />
    </template>
    <template #subtitle>
      <p class="truncate font-mono text-[11px] tabular-nums text-slate-400">
        {{ t('platformAdmin.routerInfo.subtitle', { ip: peer?.assignedIp }) }}
      </p>
    </template>

    <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
      <div
        v-if="errorText"
        role="alert"
        class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs leading-relaxed text-rose-200"
      >
        {{ errorText }}
      </div>

      <div
        v-if="installStartedAt"
        role="status"
        class="rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 py-2.5 text-xs leading-relaxed text-amber-200"
      >
        {{ t('platformAdmin.routerInfo.installStartedBanner', { time: installStartedAt }) }}
      </div>

      <div v-if="loading && !info" aria-busy="true" class="space-y-2 py-2">
        <div class="h-5 w-28 animate-pulse rounded-full bg-slate-800" />
        <div class="divide-y divide-slate-800 rounded-xl border border-slate-800 bg-slate-950/60">
          <div v-for="idx in 5" :key="idx" class="flex items-center justify-between gap-4 px-3.5 py-2.5">
            <div class="h-3 w-24 animate-pulse rounded bg-slate-800/80" />
            <div class="h-3 w-32 animate-pulse rounded bg-slate-800" />
          </div>
        </div>
        <p class="sr-only">{{ t('platformAdmin.routerInfo.reading') }}</p>
      </div>

      <template v-if="info">
        <div v-if="updateBadge" class="flex items-center gap-2">
          <span class="wd-state" :class="updateBadge.cls">
            {{ updateBadge.label }}
          </span>
          <span v-if="info.updateAvailable" class="truncate font-mono text-[11px] tabular-nums text-slate-400">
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
            <dd v-else class="min-w-0 break-words text-right font-mono text-xs tabular-nums text-slate-100">{{ row.value }}</dd>
          </div>
        </dl>
      </template>
    </div>

    <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-end sm:px-5">
      <button
        type="button"
        class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-50 sm:h-9 sm:w-auto"
        :disabled="busy"
        @click="refresh"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" aria-hidden="true" />
        {{ t('common.actions.refresh') }}
      </button>
      <button
        type="button"
        class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:cursor-not-allowed disabled:opacity-50 sm:h-9 sm:w-auto"
        :disabled="busy || !info"
        @click="checkUpdates"
      >
        <Search class="h-3.5 w-3.5" :class="{ 'animate-pulse': checking }" aria-hidden="true" />
        {{ checking ? t('platformAdmin.routerInfo.actions.checking') : t('platformAdmin.routerInfo.actions.checkUpdates') }}
      </button>
      <button
        type="button"
        class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-50 sm:h-9 sm:w-auto"
        :disabled="busy || !info?.updateAvailable || Boolean(installStartedAt)"
        :title="info?.updateAvailable ? t('platformAdmin.routerInfo.actions.installTitleAvailable') : t('platformAdmin.routerInfo.actions.installTitleNone')"
        @click="confirmInstall = true"
      >
        <Download class="h-3.5 w-3.5" aria-hidden="true" />
        {{ isDowngrade ? t('platformAdmin.routerInfo.actions.installDowngrade') : t('platformAdmin.routerInfo.actions.installUpdate') }}
      </button>
    </div>
  </BaseModal>

  <!-- Mounted after the dialog so it stacks above it (same z-index). -->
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
