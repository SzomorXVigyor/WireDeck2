<script setup lang="ts">
import { onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SandboxBanner from './components/SandboxBanner.vue'
import ToastContainer from './components/ToastContainer.vue'
import { useAuthStore } from './stores/auth'
import { usePublicConfigStore } from './stores/publicConfig'

const auth = useAuthStore()
const publicConfig = usePublicConfigStore()
const route = useRoute()
const router = useRouter()

onMounted(() => {
  void publicConfig.load()
})

watch(
  [() => auth.initialized, () => auth.isAuthenticated],
  ([initialized, isAuthenticated]) => {
    if (!initialized || isAuthenticated) return
    const requiresAuth = route.matched.some((record) => record.meta.requiresAuth)
    if (!requiresAuth || route.name === 'login') return
    const redirect = route.fullPath && route.fullPath !== '/' ? route.fullPath : undefined
    void router.replace({ name: 'login', query: redirect ? { redirect } : undefined })
  },
)
</script>

<template>
  <RouterView />
  <SandboxBanner />
  <ToastContainer />
</template>
