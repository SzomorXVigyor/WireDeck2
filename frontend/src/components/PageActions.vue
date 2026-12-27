<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import StatusBadge from './StatusBadge.vue'

/**
 * Page header buttons. Below lg they move into the phone top bar as icon buttons (label stays for screen readers).
 * A detail page passes its own name (and status), which then replaces the section name there.
 */
defineProps<{
  title?: string
  status?: string
}>()

const query = window.matchMedia('(width < 64rem)')
const compact = ref(query.matches)
const onChange = (e: MediaQueryListEvent) => (compact.value = e.matches)
query.addEventListener('change', onChange)
onUnmounted(() => query.removeEventListener('change', onChange))
</script>

<template>
  <Teleport v-if="compact && title" defer to="#wd-topbar-title">
    <p class="truncate text-sm font-semibold text-white">{{ title }}</p>
    <StatusBadge v-if="status" :status="status" />
  </Teleport>
  <Teleport defer to="#wd-topbar-actions" :disabled="!compact">
    <div class="wd-page-actions">
      <slot />
    </div>
  </Teleport>
</template>
