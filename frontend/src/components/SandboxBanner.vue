<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { usePublicConfigStore } from '../stores/publicConfig'

const { t } = useI18n()
const publicConfig = usePublicConfigStore()
</script>

<template>
  <Teleport to="body">
    <div
      v-if="publicConfig.isSandbox"
      role="status"
      aria-live="off"
      class="wd-sandbox-banner pointer-events-none fixed left-1/2 z-[45] inline-flex -translate-x-1/2 select-none items-center whitespace-nowrap rounded-t-md border border-b-0 border-amber-500/45 bg-slate-900/90 px-3 py-1 text-xs font-medium leading-tight text-amber-200 shadow-sm backdrop-blur-xs lg:rounded-full lg:border-b lg:bg-slate-900/95 lg:px-4.5 lg:py-2 lg:text-sm lg:shadow-lg lg:backdrop-blur-md"
    >
      <span>{{ t('common.sandboxBanner') }}</span>
    </div>
  </Teleport>
</template>
