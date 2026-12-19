<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useLocaleStore } from '../../../stores/locale'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { Site } from '../../../types/iam'
import { formatDateTime } from '../../../utils/format'
import { validateRequiredText } from '../../../utils/validation'
import StatusBadge from '../../../components/StatusBadge.vue'

const props = defineProps<{
  site: Site
}>()

const { t } = useI18n()
const siteStore = useSiteStore()
const localeStore = useLocaleStore()
const toast = useToastStore()

const nameDraft = ref(props.site.name)
const touched = ref(false)
const submitted = ref(false)
const saving = ref(false)

const nameErr = computed(() =>
  submitted.value || touched.value
    ? validateRequiredText(nameDraft.value, t('siteAdmin.settings.siteNameField'), { min: 2, max: 100 })
    : null,
)

watch(
  () => props.site.id,
  () => {
    nameDraft.value = props.site.name
    touched.value = false
    submitted.value = false
  },
)

watch(
  () => props.site.name,
  (next) => {
    if (!touched.value) nameDraft.value = next
  },
)

async function saveSiteName() {
  if (saving.value) return
  submitted.value = true
  const err = validateRequiredText(nameDraft.value, t('siteAdmin.settings.siteNameField'), { min: 2, max: 100 })
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  saving.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/sites/${props.site.id}/operator/settings`, {
      method: 'PATCH',
      body: JSON.stringify({ name: nameDraft.value.trim() }),
    })
    nameDraft.value = updated.name
    touched.value = false
    submitted.value = false
    toast.success(t('siteAdmin.settings.toasts.renamedSite', { name: updated.name }))
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.toasts.renameSiteFailed'))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.settings.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.settings.subtitle') }}
        </p>
      </div>
      <div class="flex items-center gap-2">
        <StatusBadge :status="site.status" size="sm" />
        <span
          class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
        >
          {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
        </span>
      </div>
    </div>

    <!-- General Settings & Site Rename -->
    <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div>
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.generalTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.settings.generalDesc') }}</p>
      </div>

      <form novalidate class="flex flex-col gap-2.5 sm:flex-row sm:items-end" @submit.prevent="saveSiteName">
        <div class="w-full sm:max-w-md sm:flex-1">
          <label for="operator-site-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.settings.siteNameLabel') }}
          </label>
          <input
            id="operator-site-name"
            v-model="nameDraft"
            type="text"
            maxlength="100"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="nameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
            @blur="touched = true"
          />
          <p v-if="nameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ nameErr }}</p>
        </div>
        <button
          type="submit"
          :disabled="saving || nameDraft.trim() === site.name"
          class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
        >
          {{ saving ? t('siteAdmin.settings.saving') : t('siteAdmin.settings.saveName') }}
        </button>
      </form>

      <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteSlug') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200" :title="site.slug || '-'">{{ site.slug || '-' }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteRole') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.role }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.settings.createdAt') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(site.createdAt) }}</dd>
        </div>
      </dl>
    </section>

    <!-- Tunnel Status & Handshake Telemetry -->
    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-sm font-semibold text-white">
          <Activity class="h-4 w-4 text-amber-400" aria-hidden="true" />
          {{ t('siteAdmin.tunnel.statusTitle') }}
        </div>
        <div class="flex items-center gap-2">
          <StatusBadge :status="site.status" size="sm" />
          <span
            class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
          >
            {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
          </span>
        </div>
      </div>

      <dl class="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 sm:gap-4 lg:grid-cols-4">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.settings.vpnMode') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.vpnMode || '-' }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.handshakeState') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.handshakeState }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.lastHandshake') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">
            {{ site.lastHandshakeAt ? new Date(site.lastHandshakeAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.tunnel.never') }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.allowedLanSubnets') }}</dt>
          <dd class="mt-1 break-words font-mono text-slate-200">
            {{ site.lanSubnets?.length ? site.lanSubnets.join(', ') : '-' }}
          </dd>
        </div>
      </dl>
    </section>
  </div>
</template>
