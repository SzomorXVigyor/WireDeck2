<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Minus, Plus } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { Site } from '../../../types/iam'
import { SITE_SERVICES, type ServiceKey, type SiteService } from '../../../utils/siteServices'
import type { PendingConfirmAction } from '../../../components/ConfirmActionModal.vue'

const props = defineProps<{
  site: Site
}>()

/** Shared with the other tab that saves the site: both send the name and the service switches together. */
const saving = defineModel<boolean>('saving', { required: true })

const emit = defineEmits<{
  updated: [site: Site]
  confirm: [action: PendingConfirmAction]
}>()

const { t } = useI18n()
const toast = useToastStore()

function requestToggleService(svc: SiteService) {
  if (saving.value) return
  const enabling = !props.site[svc.key]
  emit('confirm', {
    title: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
    itemName: `${props.site.name} (${svc.name})`,
    description: enabling
      ? t('platformAdmin.siteDetail.services.confirmEnableDesc', { service: svc.name })
      : t('platformAdmin.siteDetail.services.confirmDisableDesc', { service: svc.name }),
    confirmLabel: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
    tone: enabling ? 'success' : 'warning',
    run: () => toggleService(svc.key),
  })
}

async function toggleService(key: ServiceKey) {
  if (saving.value) return
  saving.value = true
  try {
    const nextPayload = {
      name: props.site.name,
      vncEnabled: key === 'vncEnabled' ? !props.site.vncEnabled : props.site.vncEnabled,
      webviewEnabled: key === 'webviewEnabled' ? !props.site.webviewEnabled : props.site.webviewEnabled,
    }
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${props.site.id}`, {
      method: 'PATCH',
      body: JSON.stringify(nextPayload),
    })
    emit('updated', updated)
    toast.success(t('platformAdmin.subSiteDetail.toast.servicesUpdated', { name: updated.name }))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.servicesUpdateFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="space-y-4">
    <section class="wd-list">
      <div class="wd-toolbar">
        <div>
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.services.title') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.siteDetail.services.subtitle') }}
          </p>
        </div>
      </div>
      <div class="wd-rows">
        <div
          v-for="svc in SITE_SERVICES"
          :key="svc.key"
          class="flex items-center justify-between gap-4 px-4 py-3.5"
        >
          <div class="min-w-0">
            <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <p class="text-sm font-medium text-white">{{ svc.name }}</p>
              <span
                class="wd-state"
                :class="site[svc.key] ? 'text-emerald-300' : 'text-slate-400'"
              >
                {{ site[svc.key] ? t('platformAdmin.subSiteDetail.services.enabled') : t('platformAdmin.subSiteDetail.services.disabled') }}
              </span>
            </div>
            <p class="mt-1 text-xs text-slate-400">{{ t(svc.siteDescKey) }}</p>
          </div>
          <button
            type="button"
            :disabled="saving"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
            :class="
              site[svc.key]
                ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
            "
            @click="requestToggleService(svc)"
          >
            <Minus v-if="site[svc.key]" class="h-3.5 w-3.5" aria-hidden="true" />
            <Plus v-else class="h-3.5 w-3.5" aria-hidden="true" />
            {{ site[svc.key] ? t('platformAdmin.subSiteDetail.services.disableService') : t('platformAdmin.subSiteDetail.services.enableService') }}
          </button>
        </div>
      </div>
    </section>
  </div>
</template>
