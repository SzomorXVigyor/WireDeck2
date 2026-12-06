import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import { i18n } from './locales'
import { useThemeStore } from './stores/theme'
import { useLocaleStore } from './stores/locale'
import './style.css'

async function bootstrap() {
  const app = createApp(App)
  const pinia = createPinia()
  app.use(pinia)
  app.use(i18n)
  useThemeStore(pinia).init()
  await useLocaleStore(pinia).init()
  app.use(router)
  app.mount('#app')
}

void bootstrap()
