<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { AlertTriangle, ExternalLink, Eye, KeyRound, Lock, Monitor } from 'lucide-vue-next'
import StatusBadge from '../../components/StatusBadge.vue'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import type { VncTarget } from '../../types/vnc'

const route = useRoute()
const siteStore = useSiteStore()
const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isPortal = computed(() => site.value?.scopeType === 'PORTAL')

const statusBanner = computed(() => {
  const s = site.value
  if (!s) return null
  if (!s.isActive) {
    return {
      status: 'INACTIVE',
      tone: 'border-slate-700 bg-slate-900/70 text-slate-200',
      iconTone: 'text-slate-400',
      message: 'This site is currently inactive. Tunnel connectivity and remote consoles are paused.',
    }
  }
  if (s.status === 'ONLINE') return null
  if (s.status === 'DEGRADED') {
    return {
      status: s.status,
      tone: 'border-amber-500/40 bg-amber-500/10 text-amber-200',
      iconTone: 'text-amber-400',
      message: 'Site tunnel is degraded. Remote consoles may be intermittent.',
    }
  }
  if (s.status === 'OFFLINE') {
    return {
      status: s.status,
      tone: 'border-rose-500/40 bg-rose-500/10 text-rose-200',
      iconTone: 'text-rose-400',
      message: 'Site tunnel is offline. Remote VNC consoles are currently unavailable.',
    }
  }
  return {
    status: s.status,
    tone: 'border-slate-700 bg-slate-900/70 text-slate-200',
    iconTone: 'text-slate-400',
    message: 'Site tunnel status is currently unknown. Connectivity may be unavailable.',
  }
})

const targets = ref<VncTarget[]>([])
const loading = ref(false)
const error = ref('')

async function loadTargets() {
  loading.value = true
  error.value = ''
  try {
    const res = await apiRequest<{ targets: VncTarget[] }>(`/api/v1/vnc/sites/${siteId.value}/targets`)
    targets.value = res.targets || []
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to load VNC endpoints'
  } finally {
    loading.value = false
  }
}

onMounted(loadTargets)
watch(siteId, loadTargets)

function sessionHref(targetId: string) {
  return `/sites/${encodeURIComponent(siteId.value)}/vnc/${encodeURIComponent(targetId)}`
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <section
      v-if="statusBanner"
      role="status"
      class="flex flex-col justify-between gap-3 rounded-xl border p-4 sm:flex-row sm:items-center sm:px-5"
      :class="statusBanner.tone"
    >
      <div class="flex min-w-0 items-center gap-3">
        <AlertTriangle class="h-4.5 w-4.5 shrink-0" :class="statusBanner.iconTone" aria-hidden="true" />
        <p class="text-xs leading-relaxed sm:text-sm">{{ statusBanner.message }}</p>
      </div>
      <StatusBadge :status="statusBanner.status" size="sm" class="shrink-0 self-start sm:self-center" />
    </section>

    <div>
      <h2 class="text-lg font-semibold tracking-tight text-white sm:text-xl">WebVNC Endpoints</h2>
      <p class="mt-0.5 text-xs text-slate-400">
        Select an endpoint to open its remote desktop console in a new browser tab.
      </p>
    </div>

    <div
      v-if="error"
      class="rounded-lg border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-200"
    >
      {{ error }}
    </div>

    <div
      v-if="!loading && targets.length === 0"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Monitor class="h-9 w-9 text-slate-700" />
      <p class="mt-3 text-sm font-medium text-slate-300">No active VNC endpoints</p>
      <p v-if="!isPortal" class="mt-1 max-w-md text-xs text-slate-500">
        Ask a Site Operator to add VNC edge points under Manage Site -> VNC Edge Points.
      </p>
      <p v-else class="mt-1 max-w-md text-xs text-slate-500">
        No remote consoles are currently assigned to this workspace.
      </p>
    </div>

    <div v-else class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-3 sm:gap-4">
      <a
        v-for="t in targets"
        :key="t.id"
        :href="sessionHref(t.id)"
        target="_blank"
        rel="noopener noreferrer"
        class="wd-card-interactive group flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/70 p-4 hover:border-emerald-500/50 hover:bg-slate-900 sm:p-5"
      >
        <div class="flex items-start justify-between gap-3">
          <div class="flex min-w-0 items-center gap-3">
            <div
              class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-400 transition group-hover:bg-emerald-500/25"
            >
              <Monitor class="h-5 w-5" />
            </div>
            <div class="min-w-0">
              <h3 class="truncate text-sm font-semibold text-white group-hover:text-emerald-300">
                {{ t.name }}
              </h3>
              <p v-if="t.host" class="mt-0.5 truncate font-mono text-xs text-slate-400">
                {{ t.host }}:{{ t.port }}
              </p>
            </div>
          </div>

          <ExternalLink
            class="h-4 w-4 shrink-0 text-slate-500 transition group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-emerald-400"
          />
        </div>

        <div class="mt-4 flex items-center justify-between gap-2 border-t border-slate-800/80 pt-3 text-[11px]">
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              v-if="t.viewOnly"
              class="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 font-medium text-amber-300"
            >
              <Eye class="h-3 w-3" />
              Read-only
            </span>
            <template v-if="t.host">
              <span
                v-if="t.hasPassword"
                class="inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 font-medium text-emerald-300"
              >
                <Lock class="h-3 w-3" />
                Server-side auth
              </span>
              <span
                v-else
                class="inline-flex items-center gap-1 rounded-full bg-slate-800 px-2 py-0.5 font-medium text-slate-300"
              >
                <KeyRound class="h-3 w-3" />
                Prompt on connect
              </span>
            </template>
          </div>

          <span class="shrink-0 font-medium text-emerald-400 opacity-85 group-hover:opacity-100">
            Open console
          </span>
        </div>
      </a>
    </div>
  </div>
</template>
