<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Bell, Search, X } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useAlarmStore } from '../../../stores/alarms'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import { useWebviewStore } from '../../../stores/webview'
import type { AlarmEvent, AlarmEventsResponse, AlarmSummary } from '../../../types/webview'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import { formatUserActor } from '../../../utils/userDisplay'
import AlarmKpiStrip from './AlarmKpiStrip.vue'
import AlarmEventsList from './AlarmEventsList.vue'
import AlarmAckModal from './AlarmAckModal.vue'

const { t } = useI18n()
const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()
const webviewStore = useWebviewStore()
const alarmStore = useAlarmStore()

const severityOptions = computed<SelectOption<'ALL' | 'CRITICAL' | 'WARNING' | 'INFO'>[]>(() => [
  { value: 'ALL', label: t('operator.alarms.filters.allSeverities') },
  { value: 'CRITICAL', label: t('operator.alarms.filters.critical') },
  { value: 'WARNING', label: t('operator.alarms.filters.warning') },
  { value: 'INFO', label: t('operator.alarms.filters.info') },
])

const ackOptions = computed<SelectOption<'ALL' | 'false' | 'true'>[]>(() => [
  { value: 'ALL', label: t('operator.alarms.filters.allAckStates') },
  { value: 'false', label: t('operator.alarms.filters.unacknowledged') },
  { value: 'true', label: t('operator.alarms.filters.acknowledged') },
])

const siteFilterOptions = computed<SelectOption<string>[]>(() => [
  { value: '', label: t('operator.alarms.filters.allSites') },
  ...siteStore.sites
    .filter((s) => siteStore.canViewAlarms(s))
    .map((s) => ({ value: s.id, label: siteStore.displayName(s) })),
])

const routeSiteId = computed(() => (typeof route.params.siteId === 'string' ? route.params.siteId : ''))
const isGlobal = computed(() => !routeSiteId.value)
const activeSite = computed(() => (routeSiteId.value ? siteStore.byId(routeSiteId.value) : undefined))
const isPortal = computed(() => activeSite.value?.scopeType === 'PORTAL')
const showNotifyColumn = computed(() => {
  if (!isGlobal.value) return !isPortal.value
  return siteStore.sites.some((s) => s.scopeType !== 'PORTAL')
})

function canAckEvent(ev: AlarmEvent): boolean {
  const s = siteStore.byId(ev.siteId) ?? activeSite.value
  return siteStore.canAckAlarms(s)
}

const loading = ref(false)
const usersResolved = ref(true)
const events = ref<AlarmEvent[]>([])
const summary = ref<AlarmSummary>({
  activeCount: 0,
  activeCritical: 0,
  activeWarning: 0,
  activeInfo: 0,
  unacknowledgedCount: 0,
  unacknowledgedCritical: 0,
  unacknowledgedWarning: 0,
  unacknowledgedInfo: 0,
})

const stateFilter = ref<'ACTIVE' | 'CLEARED' | 'ALL'>('ACTIVE')
const severityFilter = ref<'ALL' | 'CRITICAL' | 'WARNING' | 'INFO'>('ALL')
const ackFilter = ref<'ALL' | 'false' | 'true'>('ALL')
const siteFilter = ref<string>('')
const searchQuery = ref('')

const eventsListRef = ref<InstanceType<typeof AlarmEventsList> | null>(null)
const ackModalOpen = ref(false)
const ackTarget = ref<AlarmEvent | null>(null)

const hasActiveFilters = computed(
  () =>
    stateFilter.value !== 'ACTIVE' ||
    severityFilter.value !== 'ALL' ||
    ackFilter.value !== 'ALL' ||
    siteFilter.value !== '' ||
    searchQuery.value.trim() !== '',
)

function resetFilters() {
  stateFilter.value = 'ACTIVE'
  severityFilter.value = 'ALL'
  ackFilter.value = 'ALL'
  siteFilter.value = ''
  searchQuery.value = ''
}

let unsubAlarmWS: (() => void) | null = null
let refreshTimer: number | null = null

const filteredEvents = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return events.value
  return events.value.filter((ev) => {
    return (
      ev.ruleName.toLowerCase().includes(q) ||
      ev.registerName.toLowerCase().includes(q) ||
      ev.siteName.toLowerCase().includes(q) ||
      (ev.acknowledgedByEmail || (ev.acknowledgedByUserId ? formatUserActor(null, ev.acknowledgedByUserId, t, usersResolved.value) : '')).toLowerCase().includes(q) ||
      (ev.ackNote || '').toLowerCase().includes(q)
    )
  })
})

watch([stateFilter, severityFilter, ackFilter, siteFilter, routeSiteId], () => {
  eventsListRef.value?.resetPage()
  void loadAlarms()
})

watch(searchQuery, () => {
  eventsListRef.value?.resetPage()
})

async function loadAlarms(silent = false) {
  if (!silent) {
    loading.value = true
  }
  try {
    const params = new URLSearchParams()
    params.set('state', stateFilter.value)
    if (severityFilter.value !== 'ALL') {
      params.set('severity', severityFilter.value)
    }
    if (ackFilter.value !== 'ALL') {
      params.set('acknowledged', ackFilter.value)
    }
    params.set('limit', '500')

    let url: string
    if (isGlobal.value) {
      if (siteFilter.value) {
        params.set('siteId', siteFilter.value)
      }
      url = `/api/v1/webview/alarms?${params.toString()}`
    } else {
      url = `/api/v1/webview/sites/${routeSiteId.value}/alarms?${params.toString()}`
    }

    const res = await apiRequest<AlarmEventsResponse>(url)
    events.value = res.events || []
    usersResolved.value = res.usersResolved !== false
    summary.value = res.summary || {
      activeCount: 0,
      activeCritical: 0,
      activeWarning: 0,
      activeInfo: 0,
      unacknowledgedCount: 0,
      unacknowledgedCritical: 0,
      unacknowledgedWarning: 0,
      unacknowledgedInfo: 0,
    }
    if (!silent) {
      void alarmStore.fetchSummary()
    }
  } catch (err) {
    if (!silent) {
      toast.error(err, t('operator.alarms.loadError'))
    }
  } finally {
    loading.value = false
  }
}

function openAckModal(ev: AlarmEvent) {
  ackTarget.value = ev
  ackModalOpen.value = true
}

function handleAcknowledged(updated: AlarmEvent) {
  const idx = events.value.findIndex((e) => e.id === updated.id)
  if (idx >= 0) {
    const next = [...events.value]
    next[idx] = updated
    events.value = next
  }
  ackTarget.value = null
  void loadAlarms(true)
  void alarmStore.fetchSummary()
}

function bindLiveUpdates() {
  if (unsubAlarmWS) {
    unsubAlarmWS()
    unsubAlarmWS = null
  }
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer)
    refreshTimer = null
  }

  if (routeSiteId.value) {
    webviewStore.connect(routeSiteId.value, [])
    unsubAlarmWS = webviewStore.subscribeAlarmEvents((ev) => {
      if (ev.siteId !== routeSiteId.value) return
      const idx = events.value.findIndex((e) => e.id === ev.id)
      const prev = idx >= 0 ? events.value[idx] : undefined
      const ackChanged = prev ? Boolean(prev.acknowledgedAt) !== Boolean(ev.acknowledgedAt) : true
      if (idx >= 0 && prev && ev.state === prev.state && !ackChanged) {
        const next = [...events.value]
        const sameAckUser = ev.acknowledgedByUserId && ev.acknowledgedByUserId === prev.acknowledgedByUserId
        next[idx] = {
          ...ev,
          acknowledgedByEmail: ev.acknowledgedByEmail || (sameAckUser ? prev.acknowledgedByEmail : undefined),
        }
        events.value = next
      } else {
        void loadAlarms(true)
        void alarmStore.fetchSummary()
      }
    })
  } else {
    webviewStore.disconnect()
  }
  refreshTimer = window.setInterval(() => {
    if (!document.hidden && stateFilter.value !== 'CLEARED') {
      void loadAlarms(true)
    }
  }, routeSiteId.value ? 5000 : 10000)
}

watch(routeSiteId, () => {
  bindLiveUpdates()
})

onMounted(() => {
  void loadAlarms()
  bindLiveUpdates()
})

onUnmounted(() => {
  if (unsubAlarmWS) {
    unsubAlarmWS()
    unsubAlarmWS = null
  }
  if (routeSiteId.value) {
    webviewStore.disconnect()
  }
  if (refreshTimer !== null) {
    window.clearInterval(refreshTimer)
    refreshTimer = null
  }
})
</script>

<template>
  <div class="w-full space-y-4 sm:space-y-5">
    <!-- Header -->
    <div>
      <component
        :is="isGlobal ? 'h1' : 'h2'"
        class="flex items-center gap-2 text-lg font-semibold tracking-tight text-white sm:text-xl"
      >
        <Bell class="h-5 w-5 shrink-0 text-sky-400" />
        {{ isGlobal ? t('operator.alarms.globalTitle') : t('operator.alarms.siteTitle') }}
      </component>
      <p class="mt-0.5 text-xs text-slate-400">
        {{
          isGlobal
            ? t('operator.alarms.globalSubtitle')
            : t('operator.alarms.siteSubtitle')
        }}
      </p>
    </div>

    <AlarmKpiStrip :summary="summary" />

    <!-- Unified Filters + Events Panel -->
    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Integrated Filter Toolbar -->
      <div class="grid grid-cols-1 gap-2 border-b border-slate-800/80 bg-slate-900/40 p-3 sm:flex sm:flex-wrap sm:items-center sm:gap-2.5 sm:px-4 sm:py-3">
        <!-- State segmented pills -->
        <div class="grid h-10 grid-cols-3 rounded-lg border border-slate-700 bg-slate-950 p-0.5 text-xs sm:inline-flex sm:h-8">
          <button
            v-for="st in (['ACTIVE', 'CLEARED', 'ALL'] as const)"
            :key="st"
            type="button"
            class="inline-flex items-center justify-center rounded-md px-3 font-medium transition"
            :class="stateFilter === st ? 'bg-sky-500/20 text-sky-200' : 'text-slate-400 hover:text-white'"
            @click="stateFilter = st"
          >
            {{ st === 'ACTIVE' ? t('operator.alarms.filters.active') : st === 'CLEARED' ? t('operator.alarms.filters.cleared') : t('operator.alarms.filters.all') }}
          </button>
        </div>

        <div class="grid grid-cols-2 gap-2 sm:contents">
          <CustomSelect
            v-model="severityFilter"
            :options="severityOptions"
            size="sm"
            :aria-label="t('operator.alarms.filters.severityAria')"
            trigger-class="!h-10 sm:!h-8"
            class="sm:w-44"
          />

          <CustomSelect
            v-model="ackFilter"
            :options="ackOptions"
            size="sm"
            :aria-label="t('operator.alarms.filters.ackAria')"
            trigger-class="!h-10 sm:!h-8"
            class="sm:w-44"
          />
        </div>

        <CustomSelect
          v-if="isGlobal"
          v-model="siteFilter"
          :options="siteFilterOptions"
          size="sm"
          :aria-label="t('operator.alarms.filters.siteAria')"
          trigger-class="!h-10 sm:!h-8"
          class="w-full sm:w-56"
        />

        <div class="relative w-full sm:min-w-[200px] sm:flex-1">
          <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="t('operator.alarms.filters.searchPlaceholder')"
            class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-9 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-8"
          />
          <button
            v-if="searchQuery"
            type="button"
            :aria-label="t('common.actions.clearSearch')"
            class="absolute right-1 top-1/2 flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white sm:h-6 sm:w-6"
            @click="searchQuery = ''"
          >
            <X class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>
      </div>

      <AlarmEventsList
        ref="eventsListRef"
        :events="filteredEvents"
        :raw-events-count="events.length"
        :loading="loading"
        :is-global="isGlobal"
        :show-notify-column="showNotifyColumn"
        :has-active-filters="hasActiveFilters"
        :users-resolved="usersResolved"
        :can-ack-event="canAckEvent"
        @ack="openAckModal"
        @reset-filters="resetFilters"
      />
    </div>

    <AlarmAckModal
      :open="ackModalOpen"
      :target="ackTarget"
      @close="ackModalOpen = false"
      @acknowledged="handleAcknowledged"
    />
  </div>
</template>
