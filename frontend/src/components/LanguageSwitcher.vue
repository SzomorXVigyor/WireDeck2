<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, ChevronDown, Globe } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from './CustomSelect.vue'
import { useLocaleStore, type LocaleMode } from '../stores/locale'

const props = withDefaults(
  defineProps<{
    variant?: 'select' | 'compact'
    align?: 'left' | 'right'
  }>(),
  {
    variant: 'compact',
    align: 'right',
  },
)

const { t } = useI18n()
const localeStore = useLocaleStore()

const open = ref(false)
const rootRef = ref<HTMLElement | null>(null)
const triggerRef = ref<HTMLButtonElement | null>(null)
const optionRefs = ref<HTMLButtonElement[]>([])

const options = computed<SelectOption<LocaleMode>[]>(() => [
  {
    value: 'system',
    label: t('common.language.system', { lang: localeStore.browserDefinition.nativeLabel }),
  },
  ...localeStore.supportedLocales.map((loc) => ({
    value: loc.code as LocaleMode,
    label: loc.nativeLabel,
  })),
])

function onSelect(val: LocaleMode) {
  void localeStore.setMode(val)
  open.value = false
  triggerRef.value?.focus()
}

function toggleMenu() {
  open.value = !open.value
  if (open.value) {
    void nextTick(() => {
      const idx = Math.max(
        0,
        options.value.findIndex((o) => o.value === localeStore.mode),
      )
      optionRefs.value[idx]?.focus()
    })
  }
}

function onOptionKeydown(e: KeyboardEvent, index: number) {
  const count = options.value.length
  if (count === 0) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    optionRefs.value[(index + 1) % count]?.focus()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    optionRefs.value[(index - 1 + count) % count]?.focus()
  } else if (e.key === 'Home') {
    e.preventDefault()
    optionRefs.value[0]?.focus()
  } else if (e.key === 'End') {
    e.preventDefault()
    optionRefs.value[count - 1]?.focus()
  }
}

function onGlobalMouseDown(e: MouseEvent) {
  if (!open.value) return
  const target = e.target as Node | null
  if (rootRef.value && target && !rootRef.value.contains(target)) {
    open.value = false
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) {
    open.value = false
    triggerRef.value?.focus()
  }
}

onMounted(() => {
  document.addEventListener('mousedown', onGlobalMouseDown)
  document.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  document.removeEventListener('mousedown', onGlobalMouseDown)
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <CustomSelect
    v-if="props.variant === 'select'"
    :model-value="localeStore.mode"
    :options="options"
    :aria-label="t('common.language.selectAria')"
    trigger-class="min-h-[44px] sm:min-h-[36px]"
    class="w-full shrink-0 sm:w-52"
    @change="onSelect"
  />

  <div v-else ref="rootRef" class="relative inline-block">
    <button
      ref="triggerRef"
      type="button"
      :aria-label="t('common.language.selectAria')"
      :aria-expanded="open"
      aria-haspopup="listbox"
      class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700/80 bg-slate-900/90 px-2.5 text-xs font-medium text-slate-200 transition hover:border-sky-500/60 hover:text-white focus:border-sky-500 sm:h-8"
      @click="toggleMenu"
    >
      <Globe class="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
      <span class="font-mono text-[11px] uppercase">{{ localeStore.activeDefinition.shortLabel }}</span>
      <ChevronDown
        class="h-3.5 w-3.5 text-slate-400 transition-transform duration-150"
        :class="open ? 'rotate-180' : ''"
        aria-hidden="true"
      />
    </button>

    <div
      v-if="open"
      role="listbox"
      :aria-label="t('common.language.selectAria')"
      class="absolute z-50 mt-1.5 min-w-[176px] overflow-hidden rounded-xl border border-slate-700 bg-slate-900/95 p-1 shadow-2xl backdrop-blur-md"
      :class="props.align === 'left' ? 'left-0' : 'right-0'"
    >
      <button
        v-for="(opt, idx) in options"
        :key="opt.value"
        :ref="(el) => { if (el) optionRefs[idx] = el as HTMLButtonElement }"
        type="button"
        role="option"
        :aria-selected="localeStore.mode === opt.value"
        class="flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition sm:min-h-0"
        :class="
          localeStore.mode === opt.value
            ? 'bg-sky-500/15 font-medium text-sky-300'
            : 'text-slate-200 hover:bg-slate-800 hover:text-white'
        "
        @click="onSelect(opt.value)"
        @keydown="onOptionKeydown($event, idx)"
      >
        <span class="truncate">{{ opt.label }}</span>
        <Check
          v-if="localeStore.mode === opt.value"
          class="h-3.5 w-3.5 shrink-0 text-sky-400"
          aria-hidden="true"
        />
      </button>
    </div>
  </div>
</template>
