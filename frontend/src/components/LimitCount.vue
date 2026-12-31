<script setup lang="ts">
import { useI18n } from 'vue-i18n'

/** "3 / 5 sub-sites", amber when full. Put it in an `items-baseline` row beside a title. */
defineProps<{
  used: number
  max: number
  /** i18n key of a text with {used} and {max}. */
  message: string
}>()

const { t } = useI18n()
</script>

<template>
  <span class="whitespace-nowrap font-mono text-xs tabular-nums" :class="used >= max ? 'text-amber-200' : 'text-slate-400'">
    {{ t(message, { used, max }) }}
  </span>
</template>
