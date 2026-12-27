<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { LayoutGrid, List } from 'lucide-vue-next'
import { useViewPrefs } from '../composables/useViewPrefs'

const { t } = useI18n()
const { viewLayout, setViewLayout } = useViewPrefs()
</script>

<template>
  <div class="wd-seg shrink-0" role="group" :aria-label="t('nav.preferences.layoutTitle')">
    <button
      type="button"
      :aria-pressed="viewLayout === 'list'"
      :title="t('nav.preferences.layoutList')"
      :aria-label="t('nav.preferences.layoutList')"
      @click="setViewLayout('list')"
    >
      <List class="h-4 w-4" aria-hidden="true" />
    </button>
    <button
      type="button"
      :aria-pressed="viewLayout === 'cards'"
      :title="t('nav.preferences.layoutCards')"
      :aria-label="t('nav.preferences.layoutCards')"
      @click="setViewLayout('cards')"
    >
      <LayoutGrid class="h-4 w-4" aria-hidden="true" />
    </button>
  </div>
</template>
