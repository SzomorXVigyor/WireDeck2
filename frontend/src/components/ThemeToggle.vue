<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Moon, Sun } from 'lucide-vue-next'
import { useThemeStore } from '../stores/theme'

const { t } = useI18n()
const theme = useThemeStore()

const isDark = computed(() => theme.resolvedTheme === 'dark')
const label = computed(() =>
  isDark.value ? t('common.theme.switchToLight') : t('common.theme.switchToDark'),
)

function toggleTheme() {
  theme.setMode(isDark.value ? 'light' : 'dark')
}
</script>

<template>
  <button
    type="button"
    :aria-label="label"
    :title="label"
    class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-slate-700/80 bg-slate-900/90 text-slate-200 transition hover:border-sky-500/60 hover:text-white sm:h-8 sm:w-8"
    @click="toggleTheme"
  >
    <Sun v-if="isDark" class="h-4 w-4 text-amber-400 sm:h-3.5 sm:w-3.5" aria-hidden="true" />
    <Moon v-else class="h-4 w-4 text-sky-400 sm:h-3.5 sm:w-3.5" aria-hidden="true" />
  </button>
</template>
