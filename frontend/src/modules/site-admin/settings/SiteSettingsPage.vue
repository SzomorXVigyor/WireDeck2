<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useSiteStore } from '../../../stores/sites'
import PhysicalSiteSettings from './PhysicalSiteSettings.vue'
import SubSiteSettings from './SubSiteSettings.vue'

const route = useRoute()
const siteStore = useSiteStore()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const showSkeleton = computed(() => !site.value && (!siteStore.loaded || siteStore.loading))

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
})
</script>

<template>
  <div v-if="showSkeleton" aria-busy="true" class="w-full space-y-5 sm:space-y-6">
    <div class="space-y-2">
      <div class="h-6 w-48 animate-pulse rounded bg-slate-800" />
      <div class="h-3.5 w-72 max-w-full animate-pulse rounded bg-slate-800/70" />
    </div>
    <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    <div class="h-40 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
  </div>

  <SubSiteSettings v-else-if="site && site.scopeType === 'PORTAL'" :site="site" />
  <PhysicalSiteSettings v-else-if="site" :site="site" />
</template>
