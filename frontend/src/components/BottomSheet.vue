<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from 'lucide-vue-next'
import { useFocusTrap } from '../composables/useFocusTrap'

const props = defineProps<{
  open: boolean
  title: string
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const titleId = `wd-sheet-title-${useId()}`
const panelRef = ref<HTMLElement | null>(null)
const closeBtnRef = ref<HTMLButtonElement | null>(null)

useFocusTrap(
  computed(() => props.open),
  panelRef,
  { initialFocusRef: closeBtnRef, onEscape: () => emit('close') },
)
</script>

<template>
  <!-- Bottom sheet on phones, right-side panel from md up. -->
  <Teleport to="body">
    <Transition name="wd-sheet">
      <div v-if="open" class="fixed inset-0 z-50 flex items-end justify-end bg-black/65" @click.self="emit('close')">
        <div
          ref="panelRef"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          class="wd-sheet-panel safe-bottom safe-x flex max-h-[82dvh] w-full flex-col rounded-t-xl border-t border-slate-700 bg-slate-900 text-slate-100 shadow-2xl md:h-full md:max-h-none md:w-[26rem] md:rounded-none md:border-l md:border-t-0"
        >
          <div class="flex shrink-0 items-center justify-between gap-3 border-b border-slate-800 py-1.5 pl-4 pr-1.5">
            <h2 :id="titleId" class="min-w-0 truncate text-sm font-semibold text-white">{{ title }}</h2>
            <button
              ref="closeBtnRef"
              type="button"
              :aria-label="t('common.actions.close')"
              class="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white"
              @click="emit('close')"
            >
              <X class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
          <slot />
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
