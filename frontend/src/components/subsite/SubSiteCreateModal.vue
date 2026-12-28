<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Minus, Plus } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, Site } from '../../types/iam'
import { SITE_SERVICES, type ServiceKey } from '../../utils/siteServices'
import { firstError, validateOptionalText, validateRequiredText } from '../../utils/validation'
import BaseModal from '../BaseModal.vue'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'

const props = defineProps<{
  open: boolean
  apiScope: 'operator' | 'admin'
  /** Fixed parent site. */
  site?: Site | null
  /** Parent sites to choose from when there is no fixed one. */
  sites?: Site[]
  onCreated?: (portal: PortalDetail) => void | Promise<void>
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const nameInputRef = ref<HTMLInputElement | null>(null)
const creating = ref(false)
const parentId = ref('')
const newName = ref('')
const newDesc = ref('')
const newServices = ref<Record<ServiceKey, boolean>>({
  vncEnabled: true,
  webviewEnabled: true,
})
const newActive = ref(true)
const submitted = ref(false)

const parent = computed(() => props.site ?? props.sites?.find((s) => s.id === parentId.value) ?? null)
const parentOptions = computed<SelectOption<string>[]>(() =>
  (props.sites ?? []).map((s) => ({
    value: s.id,
    label: `${s.name} (${s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external')})`,
  })),
)

const errors = computed(() => ({
  parent: parent.value ? null : t('platformAdmin.sites.validation.selectParentSite'),
  name: validateRequiredText(newName.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 }),
  desc: validateOptionalText(newDesc.value, t('siteAdmin.settings.subSite.descriptionField'), 500),
}))
const parentErr = computed(() => (submitted.value ? errors.value.parent : null))
const nameErr = computed(() => (submitted.value ? errors.value.name : null))
const descErr = computed(() => (submitted.value ? errors.value.desc : null))

// Static classes per area: indigo in the admin area, amber in site management.
const accent = computed(() =>
  props.apiScope === 'admin'
    ? {
        focus: 'focus:border-indigo-500',
        checkbox: 'accent-indigo-500',
        button: 'bg-indigo-500 text-white hover:bg-indigo-400',
      }
    : {
        focus: 'focus:border-amber-400',
        checkbox: 'accent-amber-500',
        button: 'bg-amber-500 text-slate-950 hover:bg-amber-400',
      },
)

function resetServices() {
  newServices.value = {
    vncEnabled: Boolean(parent.value?.vncEnabled),
    webviewEnabled: Boolean(parent.value?.webviewEnabled),
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    submitted.value = false
    newName.value = ''
    newDesc.value = ''
    newActive.value = true
    if (!parent.value) parentId.value = props.sites?.[0]?.id ?? ''
    resetServices()
  },
)
watch(() => parent.value?.id, resetServices)

function toggleService(key: ServiceKey) {
  if (!parent.value?.[key]) return
  newServices.value = {
    ...newServices.value,
    [key]: !newServices.value[key],
  }
}

async function submit() {
  if (creating.value) return
  submitted.value = true
  const err = firstError(errors.value)
  if (err || !parent.value) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const { id, vncEnabled, webviewEnabled } = parent.value
  creating.value = true
  try {
    const url = props.apiScope === 'admin' ? `/api/v1/iam/admin/sites/${id}/portals` : `/api/v1/iam/sites/${id}/operator/portals`
    const created = await apiRequest<PortalDetail>(url, {
      method: 'POST',
      body: JSON.stringify({
        name: newName.value.trim(),
        description: newDesc.value.trim(),
        vncEnabled: Boolean(vncEnabled && newServices.value.vncEnabled),
        webviewEnabled: Boolean(webviewEnabled && newServices.value.webviewEnabled),
        isActive: newActive.value,
      }),
    })
    toast.success(t('siteAdmin.subSites.createModal.createdToast', { name: created.name }))
    await siteStore.fetchSites()
    await props.onCreated?.(created)
  } catch (err) {
    toast.error(err, t('siteAdmin.subSites.createModal.createFailedToast'))
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    :title="t('siteAdmin.subSites.createModal.title')"
    :subtitle="site ? t('siteAdmin.subSites.createModal.subtitle') : undefined"
    :close-aria-label="t('siteAdmin.subSites.createModal.closeAria')"
    :busy="creating"
    :initial-focus-ref="nameInputRef"
    max-width="lg"
    @close="emit('close')"
  >
    <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="submit">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
        <div v-if="!site">
          <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.sites.createSubSiteModal.parentSite') }}</p>
          <CustomSelect
            v-model="parentId"
            :options="parentOptions"
            :invalid="Boolean(parentErr)"
            :placeholder="t('platformAdmin.sites.createSubSiteModal.parentSitePlaceholder')"
            :aria-label="t('platformAdmin.sites.createSubSiteModal.parentSite')"
          />
          <p v-if="parentErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ parentErr }}</p>
        </div>

        <div>
          <label for="subsite-create-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.settings.subSite.nameLabel') }}
          </label>
          <input
            id="subsite-create-name"
            ref="nameInputRef"
            v-model="newName"
            type="text"
            maxlength="120"
            :placeholder="t('siteAdmin.subSites.createModal.namePlaceholder')"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="nameErr ? 'border-rose-500 focus:border-rose-400' : ['border-slate-700', accent.focus]"
          />
          <p v-if="nameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ nameErr }}</p>
        </div>

        <div>
          <label for="subsite-create-desc" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.settings.subSite.descriptionLabel') }}
          </label>
          <input
            id="subsite-create-desc"
            v-model="newDesc"
            type="text"
            maxlength="500"
            :placeholder="t('siteAdmin.settings.subSite.descriptionPlaceholder')"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="descErr ? 'border-rose-500 focus:border-rose-400' : ['border-slate-700', accent.focus]"
          />
          <p v-if="descErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ descErr }}</p>
        </div>

        <!-- Dynamic Service List -->
        <div class="space-y-2">
          <p class="text-xs font-medium text-slate-300">
            {{ t('siteAdmin.subSites.createModal.servicesTitle') }}
          </p>
          <div class="divide-y divide-slate-800/80 overflow-hidden rounded-xl border border-slate-800 bg-slate-950/60">
            <div
              v-for="svc in SITE_SERVICES"
              :key="svc.key"
              class="flex items-center justify-between gap-3 px-3.5 py-3"
            >
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="text-xs font-medium text-white">{{ svc.name }}</span>
                  <span
                    v-if="parent && !parent[svc.key]"
                    class="font-mono text-xs text-amber-300"
                  >
                    {{ t('siteAdmin.settings.subSite.services.disabledOnParent') }}
                  </span>
                </div>
                <p class="mt-0.5 text-[11px] text-slate-400">{{ t(svc.subSiteDescKey) }}</p>
              </div>
              <button
                type="button"
                :disabled="!parent?.[svc.key]"
                class="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg border px-2.5 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40"
                :class="
                  parent?.[svc.key] && newServices[svc.key]
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                    : 'border-slate-700 bg-slate-900 text-slate-400 hover:text-slate-200'
                "
                @click="toggleService(svc.key)"
              >
                <Minus v-if="parent?.[svc.key] && newServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                <Plus v-else class="h-3 w-3" aria-hidden="true" />
                {{
                  parent?.[svc.key] && newServices[svc.key]
                    ? t('siteAdmin.settings.subSite.services.enabled')
                    : t('siteAdmin.settings.subSite.services.disabled')
                }}
              </button>
            </div>
          </div>
        </div>

        <label class="flex cursor-pointer items-center gap-2.5 text-xs text-slate-300">
          <input
            v-model="newActive"
            type="checkbox"
            class="h-4 w-4 rounded border-slate-600 bg-slate-950"
            :class="accent.checkbox"
          />
          <span>{{ t('siteAdmin.subSites.createModal.activeImmediately') }}</span>
        </label>
      </div>

      <div class="flex shrink-0 flex-col-reverse gap-2 border-t border-slate-800 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-end">
        <button
          type="button"
          :disabled="creating"
          class="inline-flex h-10 w-full items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-4 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9 sm:w-auto"
          @click="emit('close')"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <button
          type="submit"
          :disabled="creating"
          class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg px-4 text-xs font-semibold transition disabled:opacity-50 sm:h-9 sm:w-auto"
          :class="accent.button"
        >
          {{ creating ? t('siteAdmin.subSites.createModal.creating') : t('siteAdmin.subSites.createButton') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
