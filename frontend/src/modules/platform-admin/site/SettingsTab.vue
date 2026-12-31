<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Power, Trash2 } from '@lucide/vue'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { Site, SiteLimits } from '../../../types/iam'
import { formatDateTime } from '../../../utils/format'
import { validateRequiredText } from '../../../utils/validation'
import type { PendingConfirmAction } from '../../../components/ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import DeleteConfirmModal from '../../../components/DeleteConfirmModal.vue'

const props = defineProps<{
  site: Site
}>()

/** Shared with the other tab that saves the site: both send the name and the service switches together. */
const saving = defineModel<boolean>('saving', { required: true })

const emit = defineEmits<{
  updated: [site: Site]
  refresh: []
  confirm: [action: PendingConfirmAction]
}>()

const { t } = useI18n()
const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()

const editName = ref(props.site.name)
const editNameSubmitted = ref(false)
const editNameTouched = ref(false)
const togglingActive = ref(false)
const showDeleteModal = ref(false)

const editNameErr = computed(() =>
  editNameSubmitted.value || editNameTouched.value
    ? validateRequiredText(editName.value, t('platformAdmin.sites.validation.siteNameField'), { min: 2, max: 100 })
    : null,
)

// Resource Limits edit state (empty string = platform ceiling / unlimited)
const limitMaxRouters = ref('')
const limitMaxChildPeers = ref('')
const limitMaxVpnUsers = ref('')
const limitMaxSubSites = ref('')
const limitMaxDevices = ref('')
const limitMaxRegisters = ref('')
const limitMaxHistoryPerDevice = ref('')
const limitMinPollSec = ref('1')
const limitMaxRetentionDays = ref('365')
const limitMaxStorageMb = ref('')
const savingLimits = ref(false)

const limitPollOptions = computed<SelectOption<string>[]>(() => {
  const base: SelectOption<string>[] = [
    { value: '1', label: t('platformAdmin.siteDetail.settings.pollOptions.s1') },
    { value: '5', label: t('platformAdmin.siteDetail.settings.pollOptions.s5') },
    { value: '10', label: t('platformAdmin.siteDetail.settings.pollOptions.s10') },
    { value: '15', label: t('platformAdmin.siteDetail.settings.pollOptions.s15') },
    { value: '30', label: t('platformAdmin.siteDetail.settings.pollOptions.s30') },
    { value: '60', label: t('platformAdmin.siteDetail.settings.pollOptions.m1') },
    { value: '300', label: t('platformAdmin.siteDetail.settings.pollOptions.m5') },
    { value: '900', label: t('platformAdmin.siteDetail.settings.pollOptions.m15') },
    { value: '3600', label: t('platformAdmin.siteDetail.settings.pollOptions.h1') },
  ]
  const cur = limitMinPollSec.value.trim()
  if (cur && !base.some((o) => o.value === cur)) {
    base.push({ value: cur, label: t('platformAdmin.siteDetail.settings.pollOptions.customSec', { sec: cur }) })
  }
  return base
})

const limitRetentionOptions = computed<SelectOption<string>[]>(() => {
  const base: SelectOption<string>[] = [
    { value: '1', label: t('platformAdmin.siteDetail.settings.retentionOptions.d1') },
    { value: '7', label: t('platformAdmin.siteDetail.settings.retentionOptions.d7') },
    { value: '30', label: t('platformAdmin.siteDetail.settings.retentionOptions.d30') },
    { value: '90', label: t('platformAdmin.siteDetail.settings.retentionOptions.d90') },
    { value: '365', label: t('platformAdmin.siteDetail.settings.retentionOptions.d365') },
  ]
  const cur = limitMaxRetentionDays.value.trim()
  if (cur && !base.some((o) => o.value === cur)) {
    base.push({ value: cur, label: t('platformAdmin.siteDetail.settings.retentionOptions.customDays', { days: cur }) })
  }
  return base
})

function populateLimitsForm(lim?: SiteLimits) {
  limitMaxRouters.value = lim?.maxRouters !== undefined ? String(lim.maxRouters) : ''
  limitMaxChildPeers.value = lim?.maxChildPeersPerRouter !== undefined ? String(lim.maxChildPeersPerRouter) : ''
  limitMaxVpnUsers.value = lim?.maxVpnUsers !== undefined ? String(lim.maxVpnUsers) : ''
  limitMaxSubSites.value = lim?.maxSubSites !== undefined ? String(lim.maxSubSites) : ''
  limitMaxDevices.value = lim?.maxDevices !== undefined ? String(lim.maxDevices) : ''
  limitMaxRegisters.value = lim?.maxRegisters !== undefined ? String(lim.maxRegisters) : ''
  limitMaxHistoryPerDevice.value = lim?.maxHistoryPerDevice !== undefined ? String(lim.maxHistoryPerDevice) : ''
  limitMinPollSec.value = lim?.minHistoryPollSeconds !== undefined ? String(lim.minHistoryPollSeconds) : '1'
  limitMaxRetentionDays.value = lim?.maxHistoryRetentionDays !== undefined ? String(lim.maxHistoryRetentionDays) : '365'
  limitMaxStorageMb.value = lim?.maxStorageMb !== undefined ? String(lim.maxStorageMb) : ''
}

function parseOptionalLimit(
  raw: string,
  fieldLabel: string,
  min: number,
  max: number,
): { ok: true; value?: number } | { ok: false; error: string } {
  const trimmed = raw.trim()
  if (trimmed === '') return { ok: true, value: undefined }
  if (!/^\d+$/.test(trimmed)) {
    return { ok: false, error: t('platformAdmin.siteDetail.settings.limitsInvalidNumber', { field: fieldLabel }) }
  }
  const n = Number(trimmed)
  if (!Number.isSafeInteger(n) || n < min || n > max) {
    return { ok: false, error: t('platformAdmin.siteDetail.settings.limitsInvalidNumber', { field: fieldLabel }) }
  }
  return { ok: true, value: n }
}

populateLimitsForm(props.site.limits)

async function saveSiteName() {
  if (saving.value) return
  editNameSubmitted.value = true
  const nameErr = validateRequiredText(editName.value, t('platformAdmin.sites.validation.siteNameField'), { min: 2, max: 100 })
  if (nameErr) {
    toast.error(nameErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  saving.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${props.site.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        name: editName.value.trim(),
        vncEnabled: props.site.vncEnabled,
        webviewEnabled: props.site.webviewEnabled,
      }),
    })
    emit('updated', updated)
    editName.value = updated.name
    editNameTouched.value = false
    toast.success(t('platformAdmin.siteDetail.toast.renamedSite', { name: updated.name }))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.renameFailed'))
  } finally {
    saving.value = false
  }
}

async function saveSiteLimits() {
  if (savingLimits.value) return
  const fields: Array<{
    key: keyof SiteLimits
    raw: string
    label: string
    min: number
    max: number
  }> = [
    { key: 'maxRouters', raw: limitMaxRouters.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRouters'), min: 0, max: 500 },
    { key: 'maxChildPeersPerRouter', raw: limitMaxChildPeers.value, label: t('platformAdmin.siteDetail.settings.limitsMaxChildPeers'), min: 0, max: 5 },
    { key: 'maxVpnUsers', raw: limitMaxVpnUsers.value, label: t('platformAdmin.siteDetail.settings.limitsMaxVpnUsers'), min: 0, max: 200 },
    { key: 'maxSubSites', raw: limitMaxSubSites.value, label: t('platformAdmin.siteDetail.settings.limitsMaxSubSites'), min: 0, max: 1000 },
    { key: 'maxDevices', raw: limitMaxDevices.value, label: t('platformAdmin.siteDetail.settings.limitsMaxDevices'), min: 0, max: 1000 },
    { key: 'maxRegisters', raw: limitMaxRegisters.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRegisters'), min: 0, max: 100000 },
    { key: 'maxHistoryPerDevice', raw: limitMaxHistoryPerDevice.value, label: t('platformAdmin.siteDetail.settings.limitsMaxHistoryPerDevice'), min: 0, max: 100000 },
    { key: 'minHistoryPollSeconds', raw: limitMinPollSec.value, label: t('platformAdmin.siteDetail.settings.limitsMinPollSec'), min: 1, max: 86400 },
    { key: 'maxHistoryRetentionDays', raw: limitMaxRetentionDays.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays'), min: 1, max: 365 },
    { key: 'maxStorageMb', raw: limitMaxStorageMb.value, label: t('platformAdmin.siteDetail.settings.limitsMaxStorageMb'), min: 1, max: 10485760 },
  ]
  const payload: SiteLimits = {}
  for (const f of fields) {
    const parsed = parseOptionalLimit(f.raw, f.label, f.min, f.max)
    if (!parsed.ok) {
      toast.error(parsed.error, t('siteAdmin.members.validationErrorTitle'))
      return
    }
    if (parsed.value !== undefined) {
      payload[f.key] = parsed.value
    }
  }
  savingLimits.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${props.site.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ limits: payload }),
    })
    emit('updated', updated)
    populateLimitsForm(updated.limits)
    void siteStore.fetchSites()
    toast.success(t('platformAdmin.siteDetail.toast.limitsUpdated'))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.limitsUpdateFailed'))
  } finally {
    savingLimits.value = false
  }
}

function requestToggleSiteActive() {
  if (togglingActive.value) return
  const activating = !props.site.isActive
  emit('confirm', {
    title: activating
      ? t('platformAdmin.siteDetail.settings.activateRunnerTitle')
      : t('platformAdmin.siteDetail.settings.deactivateRunnerTitle'),
    itemName: `${props.site.name} (${props.site.slug})`,
    description: activating
      ? t('platformAdmin.siteDetail.settings.activateRunnerConfirmDesc')
      : t('platformAdmin.siteDetail.settings.deactivateRunnerConfirmDesc'),
    confirmLabel: activating
      ? t('platformAdmin.siteDetail.settings.activateSiteBtn')
      : t('platformAdmin.siteDetail.settings.deactivateSiteBtn'),
    tone: activating ? 'success' : 'warning',
    run: toggleSiteActive,
  })
}

async function toggleSiteActive() {
  if (togglingActive.value) return
  const cur = props.site
  togglingActive.value = true
  try {
    const action = cur.isActive ? 'deactivate' : 'activate'
    const { warnings, ...updated } = await apiRequest<Site & { warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${cur.id}/${action}`,
      { method: 'POST' },
    )
    emit('updated', updated)
    toast.success(
      cur.isActive
        ? t('platformAdmin.siteDetail.toast.siteDeactivated', { name: cur.name })
        : t('platformAdmin.siteDetail.toast.siteActivated', { name: cur.name }),
    )
    if (warnings?.length) {
      toast.warning(warnings.join(' '))
    }
    emit('refresh')
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.siteStateFailed'))
  } finally {
    togglingActive.value = false
  }
}

async function confirmDeleteSite() {
  const cur = props.site
  showDeleteModal.value = false
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${cur.id}`, { method: 'DELETE' })
    toast.success(t('platformAdmin.siteDetail.toast.siteDeleted', { name: cur.name }))
    await router.push('/admin/sites')
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.siteDeleteFailed'))
  }
}
</script>

<template>
  <div class="space-y-5">
    <!-- General Info & Rename -->
    <section class="wd-panel p-4 sm:p-5 space-y-4">
      <div>
        <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.settings.generalTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.generalDesc') }}</p>
      </div>

      <form novalidate class="flex flex-col gap-2.5 sm:flex-row sm:items-end" @submit.prevent="saveSiteName">
        <div class="w-full sm:max-w-md sm:flex-1">
          <label for="site-edit-name" class="mb-1 block text-xs text-slate-400">
            {{ t('platformAdmin.sites.createSiteModal.siteName') }}
          </label>
          <input
            id="site-edit-name"
            v-model="editName"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
            @blur="editNameTouched = true"
          />
          <p v-if="editNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
        </div>
        <button
          type="submit"
          :disabled="saving"
          class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
        >
          {{ t('platformAdmin.siteDetail.settings.saveName') }}
        </button>
      </form>

      <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.settings.siteId') }}</dt>
          <dd class="mt-1 break-all font-mono text-slate-200">{{ site.id }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.slug') }}</dt>
          <dd class="mt-1 font-mono text-slate-200">{{ site.slug }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.createdAt') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(site.createdAt) }}</dd>
        </div>
      </dl>
    </section>

    <!-- Resource Limits -->
    <section class="space-y-4 wd-panel p-4 sm:p-5">
      <div>
        <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.settings.limitsTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsDesc') }}</p>
      </div>

      <form novalidate class="space-y-4" @submit.prevent="saveSiteLimits">
        <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <div>
            <label for="site-limit-routers" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxRouters') }}
            </label>
            <input
              id="site-limit-routers"
              v-model="limitMaxRouters"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultRoutersPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-child-peers" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxChildPeers') }}
            </label>
            <input
              id="site-limit-child-peers"
              v-model="limitMaxChildPeers"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultChildPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-vpn-users" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxVpnUsers') }}
            </label>
            <input
              id="site-limit-vpn-users"
              v-model="limitMaxVpnUsers"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultVpnUsersPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-sub-sites" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxSubSites') }}
            </label>
            <input
              id="site-limit-sub-sites"
              v-model="limitMaxSubSites"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsUnlimitedPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-devices" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxDevices') }}
            </label>
            <input
              id="site-limit-devices"
              v-model="limitMaxDevices"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultDevicesPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-registers" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxRegisters') }}
            </label>
            <input
              id="site-limit-registers"
              v-model="limitMaxRegisters"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultRegistersPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <label for="site-limit-history-per-device" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxHistoryPerDevice') }}
            </label>
            <input
              id="site-limit-history-per-device"
              v-model="limitMaxHistoryPerDevice"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultHistoryPerDevicePlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
          <div>
            <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsMinPollSec') }}</p>
            <CustomSelect
              v-model="limitMinPollSec"
              :options="limitPollOptions"
              :aria-label="t('platformAdmin.siteDetail.settings.limitsMinPollSec')"
              trigger-class="h-10"
            />
          </div>
          <div>
            <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays') }}</p>
            <CustomSelect
              v-model="limitMaxRetentionDays"
              :options="limitRetentionOptions"
              :aria-label="t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays')"
              trigger-class="h-10"
            />
          </div>
          <div>
            <label for="site-limit-storage-mb" class="mb-1 block text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.limitsMaxStorageMb') }}
            </label>
            <input
              id="site-limit-storage-mb"
              v-model="limitMaxStorageMb"
              type="text"
              inputmode="numeric"
              :placeholder="t('platformAdmin.siteDetail.settings.limitsUnlimitedPlaceholder')"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
            />
          </div>
        </div>
        <div class="flex justify-end">
          <button
            type="submit"
            :disabled="savingLimits"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
          >
            {{ savingLimits ? t('platformAdmin.siteDetail.settings.limitsSaving') : t('platformAdmin.siteDetail.settings.limitsSave') }}
          </button>
        </div>
      </form>
    </section>

    <!-- Runner Activation / Deactivation -->
    <section class="flex flex-col gap-3 wd-panel p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-white">
          {{ site.isActive ? t('platformAdmin.siteDetail.settings.deactivateRunnerTitle') : t('platformAdmin.siteDetail.settings.activateRunnerTitle') }}
        </h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{
            site.isActive
              ? t('platformAdmin.siteDetail.settings.deactivateRunnerCardDesc')
              : t('platformAdmin.siteDetail.settings.activateRunnerCardDesc')
          }}
        </p>
      </div>
      <button
        type="button"
        :disabled="togglingActive"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
        :class="
          site.isActive
            ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
            : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
        "
        @click="requestToggleSiteActive"
      >
        <Power class="h-3.5 w-3.5" aria-hidden="true" />
        {{ site.isActive ? t('platformAdmin.siteDetail.settings.deactivateSiteBtn') : t('platformAdmin.siteDetail.settings.activateSiteBtn') }}
      </button>
    </section>

    <!-- Danger Zone: Delete Site -->
    <section class="flex flex-col gap-3 rounded-lg border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-rose-200">{{ t('platformAdmin.siteDetail.settings.deleteTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('platformAdmin.siteDetail.settings.deleteCardDesc') }}
        </p>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:h-9 sm:self-auto"
        @click="showDeleteModal = true"
      >
        <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('platformAdmin.siteDetail.settings.deleteTitle') }}
      </button>
    </section>

    <DeleteConfirmModal
      :open="showDeleteModal"
      :title="t('platformAdmin.siteDetail.settings.deleteTitle')"
      :item-name="site.name"
      :description="t('platformAdmin.siteDetail.settings.deleteModalDesc')"
      :confirm-label="t('platformAdmin.siteDetail.settings.deleteTitle')"
      :require-confirm-text="site.slug"
      :confirm-input-label="t('platformAdmin.siteDetail.settings.deleteConfirmInputLabel')"
      @close="showDeleteModal = false"
      @confirm="confirmDeleteSite"
    />
  </div>
</template>
