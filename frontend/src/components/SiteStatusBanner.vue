<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle } from 'lucide-vue-next'
import type { Site } from '../types/iam'
import StatusBadge from './StatusBadge.vue'

/** Tells why a site may not respond. Renders nothing while the site is online. */
const props = defineProps<{
  site?: Site | null
  /** Page whose wording to use: `operator.<page>.banner*`. */
  page: 'siteOverview' | 'vnc'
}>()

const { t } = useI18n()

const NEUTRAL = { tone: 'border-slate-700 bg-slate-900/70 text-slate-200', iconTone: 'text-slate-400' }

const banner = computed(() => {
  const s = props.site
  if (!s) return null
  if (!s.isActive) return { status: 'INACTIVE', ...NEUTRAL, message: t(`operator.${props.page}.bannerInactive`) }
  switch (s.status) {
    case 'ONLINE':
      return null
    case 'DEGRADED':
      return {
        status: s.status,
        tone: 'border-amber-500/40 bg-amber-500/10 text-amber-200',
        iconTone: 'text-amber-400',
        message: t(`operator.${props.page}.bannerDegraded`),
      }
    case 'OFFLINE':
      return {
        status: s.status,
        tone: 'border-rose-500/40 bg-rose-500/10 text-rose-200',
        iconTone: 'text-rose-400',
        message: t(`operator.${props.page}.bannerOffline`),
      }
    default:
      return { status: s.status, ...NEUTRAL, message: t(`operator.${props.page}.bannerUnknown`) }
  }
})
</script>

<template>
  <section
    v-if="banner"
    role="status"
    class="flex flex-col justify-between gap-3 rounded-xl border p-4 sm:flex-row sm:items-center sm:px-5"
    :class="banner.tone"
  >
    <div class="flex min-w-0 items-center gap-3">
      <AlertTriangle class="h-4.5 w-4.5 shrink-0" :class="banner.iconTone" aria-hidden="true" />
      <p class="text-xs leading-relaxed sm:text-sm">{{ banner.message }}</p>
    </div>
    <StatusBadge :status="banner.status" class="shrink-0 self-start sm:self-center" />
  </section>
</template>
