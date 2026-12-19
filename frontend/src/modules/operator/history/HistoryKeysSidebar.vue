<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, Search, X } from 'lucide-vue-next'
import type { HistoryKeyInfo } from '../../../types/webview'

const props = defineProps<{
  keys: HistoryKeyInfo[]
  selectedIds: string[]
  open: boolean
  colorForMapping: (mappingId: string) => string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  toggle: [mappingId: string]
  'select-all': [visibleIds: string[]]
  clear: []
}>()

const { t } = useI18n()
const keySearch = ref('')

const filteredKeys = computed(() => {
  const q = keySearch.value.trim().toLowerCase()
  if (!q) return props.keys
  return props.keys.filter(
    (k) =>
      k.registerName.toLowerCase().includes(q) ||
      k.deviceName.toLowerCase().includes(q) ||
      k.protocol.toLowerCase().includes(q),
  )
})

function handleSelectAllVisible() {
  emit(
    'select-all',
    filteredKeys.value.map((k) => k.registerMappingId),
  )
}
</script>

<template>
  <aside
    class="flex min-w-0 flex-col rounded-xl border border-slate-800 bg-slate-900/60 lg:self-start"
    :class="open ? '' : 'lg:hidden'"
  >
    <div class="flex items-center justify-between gap-2 px-3.5 py-2.5 lg:px-4 lg:py-3">
      <!-- Mobile/Tablet Accordion Trigger (< lg) -->
      <button
        type="button"
        class="flex min-h-[36px] min-w-0 flex-1 items-center gap-2 text-left text-xs font-semibold uppercase tracking-wider text-slate-300 transition hover:text-white lg:hidden"
        :aria-expanded="open"
        @click="emit('update:open', !open)"
      >
        <ChevronDown
          class="h-4 w-4 shrink-0 text-slate-400 transition-transform"
          :class="open ? '' : '-rotate-90'"
          aria-hidden="true"
        />
        <span class="truncate">{{ t('operator.history.keysHeading', { selected: selectedIds.length, total: keys.length }) }}</span>
      </button>

      <!-- Desktop Static Panel Heading (lg+) -->
      <span class="hidden min-w-0 flex-1 truncate text-xs font-semibold uppercase tracking-wider text-slate-300 lg:block">
        {{ t('operator.history.keysHeading', { selected: selectedIds.length, total: keys.length }) }}
      </span>

      <div class="flex shrink-0 items-center gap-1 text-[11px]">
        <button
          type="button"
          class="inline-flex h-7 items-center rounded-md px-1.5 font-medium text-sky-300 transition hover:bg-slate-800/80"
          @click="handleSelectAllVisible"
        >
          {{ t('operator.history.selectAll') }}
        </button>
        <button
          type="button"
          class="inline-flex h-7 items-center rounded-md px-1.5 font-medium text-slate-400 transition hover:bg-slate-800/80 hover:text-slate-200"
          @click="emit('clear')"
        >
          {{ t('operator.history.clearSelection') }}
        </button>
      </div>
    </div>

    <div v-if="open" class="space-y-2.5 border-t border-slate-800/80 p-3 sm:p-3.5">
      <div class="relative min-w-0">
        <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
        <input
          v-model="keySearch"
          type="text"
          :aria-label="t('operator.history.filterAria')"
          :placeholder="t('operator.history.filterPlaceholder')"
          class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-8 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-8"
        />
        <button
          v-if="keySearch"
          type="button"
          :aria-label="t('common.actions.clearSearch')"
          class="absolute right-1 top-1/2 flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white sm:h-6 sm:w-6"
          @click="keySearch = ''"
        >
          <X class="h-3.5 w-3.5" aria-hidden="true" />
        </button>
      </div>

      <div class="max-h-[260px] space-y-1.5 overflow-y-auto pr-1 lg:max-h-[420px]">
        <button
          v-for="k in filteredKeys"
          :key="k.registerMappingId"
          type="button"
          :aria-pressed="selectedIds.includes(k.registerMappingId)"
          class="flex min-h-[44px] w-full items-start gap-2.5 rounded-lg border px-2.5 py-2 text-left text-xs transition sm:min-h-0"
          :class="
            selectedIds.includes(k.registerMappingId)
              ? 'border-sky-500/50 bg-sky-500/15'
              : 'border-slate-800/80 bg-slate-950/50 hover:border-slate-700 hover:bg-slate-800/40'
          "
          @click="emit('toggle', k.registerMappingId)"
        >
          <span
            class="mt-1 h-2.5 w-2.5 shrink-0 rounded-full"
            :style="{
              backgroundColor: selectedIds.includes(k.registerMappingId) ? colorForMapping(k.registerMappingId) : '#475569',
            }"
          />
          <div class="min-w-0 flex-1">
            <p class="truncate font-medium text-white" :title="k.registerName">
              {{ k.registerName }}
              <span v-if="!k.isActive" class="ml-1 font-normal text-amber-400">{{ t('operator.history.keyPaused') }}</span>
            </p>
            <p v-if="k.deviceName" class="truncate text-[11px] text-slate-400" :title="k.deviceName">{{ k.deviceName }}</p>
          </div>
        </button>
        <p v-if="filteredKeys.length === 0" class="py-4 text-center text-xs text-slate-500">
          {{ t('operator.history.noMatchingKeys') }}
        </p>
      </div>
    </div>
  </aside>
</template>
