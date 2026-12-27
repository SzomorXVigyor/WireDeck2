<script lang="ts">
import { reactive } from 'vue'

// Survives tab unmount/remount so an in-flight service PATCH cannot be double-submitted.
const savingServicePortals = reactive(new Set<string>())
</script>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Minus, Plus } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail } from '../../types/iam'
import ConfirmActionModal from '../ConfirmActionModal.vue'

type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface ServiceDef {
  key: ServiceKey
  parentKey: 'parentVncEnabled' | 'parentWebviewEnabled'
  name: string
  description: string
}

const props = defineProps<{
  portal: PortalDetail
  parentSiteId: string
  apiScope: 'operator' | 'admin'
  itemTitle?: string
  onUpdated?: (portal: PortalDetail) => void
}>()

const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const saving = computed(() => savingServicePortals.has(props.portal.id))
const pendingService = ref<ServiceDef | null>(null)

const services = computed<ServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    parentKey: 'parentVncEnabled',
    name: 'WebVNC',
    description: t('siteAdmin.settings.subSite.services.vncDesc'),
  },
  {
    key: 'webviewEnabled',
    parentKey: 'parentWebviewEnabled',
    name: 'WebView',
    description: t('siteAdmin.settings.subSite.services.webviewDesc'),
  },
])

const pendingEnabling = computed(() =>
  pendingService.value ? !props.portal[pendingService.value.key] : false,
)

const apiUrl = computed(() =>
  props.apiScope === 'admin'
    ? `/api/v1/iam/admin/sites/${props.parentSiteId}/portals/${props.portal.id}`
    : `/api/v1/iam/sites/${props.parentSiteId}/operator/portals/${props.portal.id}`,
)

function requestToggle(svc: ServiceDef) {
  if (saving.value) return
  if (!props.portal[svc.parentKey] && !props.portal[svc.key]) return
  pendingService.value = svc
}

async function confirmToggle() {
  const svc = pendingService.value
  const portalId = props.portal.id
  if (!svc || savingServicePortals.has(portalId)) return
  savingServicePortals.add(portalId)
  try {
    const updated = await apiRequest<PortalDetail>(apiUrl.value, {
      method: 'PATCH',
      body: JSON.stringify({
        [svc.key]: !props.portal[svc.key],
      }),
    })
    pendingService.value = null
    props.onUpdated?.(updated)
    toast.success(t('siteAdmin.settings.subSite.toasts.servicesUpdated', { name: updated.name }))
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('siteAdmin.settings.subSite.toasts.servicesUpdateFailed'))
  } finally {
    savingServicePortals.delete(portalId)
  }
}
</script>

<template>
  <section class="wd-list">
    <div class="wd-toolbar">
      <div>
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.services.title') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.settings.subSite.services.subtitle') }}
        </p>
      </div>
    </div>

    <div class="wd-rows">
      <div
        v-for="svc in services"
        :key="svc.key"
        class="flex items-center justify-between gap-4 px-4 py-3.5"
      >
        <div class="min-w-0">
          <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <p class="text-sm font-medium text-white">{{ svc.name }}</p>
            <span
              class="wd-state"
              :class="portal[svc.key] ? 'text-emerald-300' : 'text-slate-400'"
            >
              {{ portal[svc.key] ? t('siteAdmin.settings.subSite.services.enabled') : t('siteAdmin.settings.subSite.services.disabled') }}
            </span>
            <span
              v-if="!portal[svc.parentKey]"
              class="font-mono text-xs text-amber-300"
            >
              {{ t('siteAdmin.settings.subSite.services.disabledOnParent') }}
            </span>
          </div>
          <p class="mt-1 text-xs text-slate-400">{{ svc.description }}</p>
        </div>
        <button
          type="button"
          :disabled="saving || (!portal[svc.parentKey] && !portal[svc.key])"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-50 sm:h-9 sm:self-auto"
          :class="
            portal[svc.key]
              ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
              : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
          "
          @click="requestToggle(svc)"
        >
          <Minus v-if="portal[svc.key]" class="h-3.5 w-3.5" aria-hidden="true" />
          <Plus v-else class="h-3.5 w-3.5" aria-hidden="true" />
          {{ portal[svc.key] ? t('siteAdmin.settings.subSite.services.disableService') : t('siteAdmin.settings.subSite.services.enableService') }}
        </button>
      </div>
    </div>

    <ConfirmActionModal
      :open="pendingService !== null"
      :title="
        pendingService
          ? pendingEnabling
            ? t('siteAdmin.settings.subSite.services.confirmEnableTitle', { service: pendingService.name })
            : t('siteAdmin.settings.subSite.services.confirmDisableTitle', { service: pendingService.name })
          : ''
      "
      :item-name="pendingService ? `${itemTitle || portal.name} (${pendingService.name})` : ''"
      :description="
        pendingService
          ? pendingEnabling
            ? t(
                apiScope === 'admin'
                  ? 'platformAdmin.subSiteDetail.services.confirmEnableDesc'
                  : 'siteAdmin.settings.subSite.services.confirmEnableDesc',
                { service: pendingService.name },
              )
            : t(
                apiScope === 'admin'
                  ? 'platformAdmin.subSiteDetail.services.confirmDisableDesc'
                  : 'siteAdmin.settings.subSite.services.confirmDisableDesc',
                { service: pendingService.name },
              )
          : ''
      "
      :confirm-label="
        pendingService
          ? pendingEnabling
            ? t('siteAdmin.settings.subSite.services.confirmEnableTitle', { service: pendingService.name })
            : t('siteAdmin.settings.subSite.services.confirmDisableTitle', { service: pendingService.name })
          : ''
      "
      :tone="pendingEnabling ? 'success' : 'warning'"
      :busy="saving"
      @close="pendingService = null"
      @confirm="confirmToggle"
    />
  </section>
</template>
