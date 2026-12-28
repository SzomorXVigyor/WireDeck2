<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const { t, te } = useI18n()

const props = defineProps<{
  status: string
}>()

const label = computed(() => {
  const key = `common.status.${props.status}`
  return te(key) ? t(key) : props.status
})

const tone = computed(() => {
  switch (props.status) {
    case 'ONLINE':
    case 'ACTIVE':
    case 'RUNNING':
      return 'text-emerald-300'
    case 'DEGRADED':
    case 'INVITED':
      return 'text-amber-300'
    case 'OFFLINE':
    case 'DISABLED':
    case 'STOPPED':
      return 'text-rose-300'
    default:
      return 'text-slate-300'
  }
})
</script>

<template>
  <span class="wd-state" :class="tone">{{ label }}</span>
</template>
