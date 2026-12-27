<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Eye, KeyRound, Lock } from 'lucide-vue-next'
import type { VncTarget } from '../types/vnc'

/** How a VNC endpoint signs in and whether it is read-only. */
defineProps<{
  target: VncTarget
}>()

const { t } = useI18n()
</script>

<template>
  <span v-if="target.host" class="inline-flex items-center gap-1" :class="{ 'text-emerald-300': target.hasPassword }">
    <component :is="target.hasPassword ? Lock : KeyRound" class="h-3 w-3 shrink-0" aria-hidden="true" />
    {{ target.hasPassword ? t('operator.vnc.serverSideAuth') : t('operator.vnc.promptOnConnect') }}
  </span>
  <span v-if="target.viewOnly" class="inline-flex items-center gap-1 text-amber-300">
    <Eye class="h-3 w-3 shrink-0" aria-hidden="true" />
    {{ t('operator.vnc.readOnly') }}
  </span>
</template>
