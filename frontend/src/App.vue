<script setup lang="ts">
import { watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ToastContainer from './components/ToastContainer.vue'
import { useAuthStore } from './stores/auth'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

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
  <ToastContainer />
</template>
