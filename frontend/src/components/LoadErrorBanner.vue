<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertTriangle } from 'lucide-vue-next'

/** Shown in place of content that failed to load, with a way to try again. */
defineProps<{
  message: string
  title?: string
}>()

const emit = defineEmits<{
  retry: []
}>()

const { t } = useI18n()
</script>

<template>
  <div
    role="alert"
    class="flex flex-col items-start justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
  >
    <div class="flex min-w-0 items-start gap-2.5">
      <AlertTriangle class="h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
      <div class="min-w-0 break-words">
        <p v-if="title" class="mb-0.5 font-semibold text-rose-100">{{ title }}</p>
        <p>{{ message }}</p>
      </div>
    </div>
    <button
      type="button"
      class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
      @click="emit('retry')"
    >
      {{ t('common.actions.retry') }}
    </button>
  </div>
</template>
