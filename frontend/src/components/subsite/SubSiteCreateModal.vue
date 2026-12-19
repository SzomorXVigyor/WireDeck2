<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Minus, Plus } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, Site } from '../../types/iam'
import { validateOptionalText, validateRequiredText } from '../../utils/validation'
import BaseModal from '../BaseModal.vue'

type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface ServiceDef {
  key: ServiceKey
  name: string
  description: string
}

const props = withDefaults(
  defineProps<{
    open: boolean
    site: Site | null | undefined
    apiScope: 'operator' | 'admin'
    accent?: 'amber' | 'indigo'
  }>(),
  {
    accent: 'amber',
  },
)

const emit = defineEmits<{
  close: []
  created: [portal: PortalDetail]
}>()

const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const nameInputRef = ref<HTMLInputElement | null>(null)
const creating = ref(false)
const newName = ref('')
const newDesc = ref('')
const newServices = ref<Record<ServiceKey, boolean>>({
  vncEnabled: true,
  webviewEnabled: true,
})
const newActive = ref(true)
const submitted = ref(false)

const serviceDefs = computed<ServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    name: 'WebVNC',
    description: t('siteAdmin.settings.subSite.services.vncDesc'),
  },
  {
    key: 'webviewEnabled',
    name: 'WebView',
    description: t('siteAdmin.settings.subSite.services.webviewDesc'),
  },
])

const nameErr = computed(() =>
  submitted.value
    ? validateRequiredText(newName.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
    : null,
)
const descErr = computed(() =>
  submitted.value
    ? validateOptionalText(newDesc.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
    : null,
)

const focusBorderClass = computed(() =>
  props.accent === 'indigo' ? 'focus:border-indigo-500' : 'focus:border-amber-400',
)
const primaryBtnClass = computed(() =>
  props.accent === 'indigo'
    ? 'bg-indigo-500 text-white hover:bg-indigo-400'
    : 'bg-amber-500 text-slate-950 hover:bg-amber-400',
)
const checkboxClass = computed(() =>
  props.accent === 'indigo'
    ? 'text-indigo-500 focus:ring-indigo-500'
    : 'text-amber-500 focus:ring-amber-500',
)

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    submitted.value = false
    newName.value = ''
    newDesc.value = ''
    newServices.value = {
      vncEnabled: Boolean(props.site?.vncEnabled),
      webviewEnabled: Boolean(props.site?.webviewEnabled),
    }
    newActive.value = true
  },
)

function toggleService(key: ServiceKey) {
  if (!props.site?.[key]) return
  newServices.value = {
    ...newServices.value,
    [key]: !newServices.value[key],
  }
}

async function submit() {
  if (!props.site || creating.value) return
  submitted.value = true
  const nErr = validateRequiredText(newName.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(newDesc.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  creating.value = true
  try {
    const url =
      props.apiScope === 'admin'
        ? `/api/v1/iam/admin/sites/${props.site.id}/portals`
        : `/api/v1/iam/sites/${props.site.id}/operator/portals`
    const created = await apiRequest<PortalDetail>(url, {
      method: 'POST',
      body: JSON.stringify({
        name: newName.value.trim(),
        description: newDesc.value.trim(),
        vncEnabled: Boolean(props.site.vncEnabled && newServices.value.vncEnabled),
        webviewEnabled: Boolean(props.site.webviewEnabled && newServices.value.webviewEnabled),
        isActive: newActive.value,
      }),
    })
    toast.success(t('siteAdmin.subSites.createModal.createdToast', { name: created.name }))
    await siteStore.fetchSites()
    emit('created', created)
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
    :subtitle="t('siteAdmin.subSites.createModal.subtitle')"
    :close-aria-label="t('siteAdmin.subSites.createModal.closeAria')"
    :busy="creating"
    :initial-focus-ref="nameInputRef"
    max-width="lg"
    @close="emit('close')"
  >
    <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="submit">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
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
            :class="nameErr ? 'border-rose-500 focus:border-rose-400' : ['border-slate-700', focusBorderClass]"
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
            :class="descErr ? 'border-rose-500 focus:border-rose-400' : ['border-slate-700', focusBorderClass]"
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
              v-for="svc in serviceDefs"
              :key="svc.key"
              class="flex items-center justify-between gap-3 px-3.5 py-3"
            >
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="text-xs font-medium text-white">{{ svc.name }}</span>
                  <span
                    v-if="!site?.[svc.key]"
                    class="rounded-full bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300"
                  >
                    {{ t('siteAdmin.settings.subSite.services.disabledOnParent') }}
                  </span>
                </div>
                <p class="mt-0.5 text-[11px] text-slate-400">{{ svc.description }}</p>
              </div>
              <button
                type="button"
                :disabled="!site?.[svc.key]"
                class="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg border px-2.5 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40"
                :class="
                  site?.[svc.key] && newServices[svc.key]
                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
                    : 'border-slate-700 bg-slate-900 text-slate-400 hover:text-slate-200'
                "
                @click="toggleService(svc.key)"
              >
                <Minus v-if="site?.[svc.key] && newServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                <Plus v-else class="h-3 w-3" aria-hidden="true" />
                {{
                  site?.[svc.key] && newServices[svc.key]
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
            :class="checkboxClass"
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
          :class="primaryBtnClass"
        >
          {{ creating ? t('siteAdmin.subSites.createModal.creating') : t('siteAdmin.subSites.createButton') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
