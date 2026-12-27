<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DashboardLayoutConfig, TileDensity, WebviewDashboard } from '../../types/webview'
import { resolveDashboardLayout } from '../../utils/tiles'
import { firstError, validateIntegerRange, validateRequiredText } from '../../utils/validation'
import { useToastStore } from '../../stores/toast'
import BaseModal from '../BaseModal.vue'
import NumericTextInput from '../NumericTextInput.vue'

export interface DashboardOptionsPayload {
  name: string
  pollIntervalMs: number
  isDefault: boolean
  layout: DashboardLayoutConfig
}

const props = defineProps<{
  open: boolean
  dashboard: WebviewDashboard | null
  defaultIfNew?: boolean
  /** Sub-sites own only the default flag; the rest is shared with the parent site. */
  defaultOnly?: boolean
  submitLabel?: string
}>()

const emit = defineEmits<{
  close: []
  save: [payload: DashboardOptionsPayload]
}>()

const toast = useToastStore()
const { t } = useI18n()

const name = ref('')
const pollIntervalMs = ref('1000')
const isDefault = ref(false)
const density = ref<TileDensity>('comfortable')
const submitted = ref(false)
const touched = ref<Record<string, boolean>>({})

const densityOptions = computed(
  () =>
    [
      {
        value: 'compact' as const,
        label: t('siteAdmin.dashboardOptions.density.compactLabel'),
        sub: t('siteAdmin.dashboardOptions.density.compactSub'),
      },
      {
        value: 'comfortable' as const,
        label: t('siteAdmin.dashboardOptions.density.comfortableLabel'),
        sub: t('siteAdmin.dashboardOptions.density.comfortableSub'),
      },
      {
        value: 'spacious' as const,
        label: t('siteAdmin.dashboardOptions.density.spaciousLabel'),
        sub: t('siteAdmin.dashboardOptions.density.spaciousSub'),
      },
    ] as const,
)

const fieldErrors = computed(() => ({
  name: validateRequiredText(name.value, t('siteAdmin.dashboardOptions.nameLabel'), { min: 1, max: 100 }),
  pollIntervalMs: validateIntegerRange(
    pollIntervalMs.value,
    t('siteAdmin.dashboardOptions.pollIntervalField'),
    1000,
    60000,
    { required: true },
  ),
}))

function showErr(field: 'name' | 'pollIntervalMs'): string | null {
  return submitted.value || touched.value[field] ? fieldErrors.value[field] : null
}

function hydrate() {
  submitted.value = false
  touched.value = {}
  if (props.dashboard) {
    name.value = props.dashboard.name
    pollIntervalMs.value = String(props.dashboard.pollIntervalMs || 1000)
    isDefault.value = props.dashboard.isDefault
    const layout = resolveDashboardLayout(props.dashboard.layout)
    density.value = layout.density
  } else {
    name.value = ''
    pollIntervalMs.value = '1000'
    isDefault.value = Boolean(props.defaultIfNew)
    density.value = 'comfortable'
  }
}

watch(
  () => [props.open, props.dashboard] as const,
  ([isOpen]) => {
    if (isOpen) hydrate()
  },
  { immediate: true },
)

function handleSubmit() {
  submitted.value = true
  const err = props.defaultOnly ? null : firstError(fieldErrors.value)
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  emit('save', {
    name: name.value.trim(),
    pollIntervalMs: Math.round(Number(pollIntervalMs.value)),
    isDefault: isDefault.value,
    layout: {
      density: density.value,
    },
  })
}
</script>

<template>
  <BaseModal
    :open="open"
    :title="dashboard ? t('siteAdmin.dashboardOptions.editTitle') : t('siteAdmin.dashboardOptions.createTitle')"
    max-width="md"
    @close="emit('close')"
  >
    <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="handleSubmit">
      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
        <div v-if="!defaultOnly">
          <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.dashboardOptions.nameLabel') }}</label>
          <input
            v-model="name"
            :placeholder="t('siteAdmin.dashboardOptions.namePlaceholder')"
            class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-xs text-white focus:outline-none"
            :class="showErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
            @blur="touched.name = true"
          />
          <p v-if="showErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showErr('name') }}</p>
        </div>

        <div v-if="!defaultOnly">
          <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.dashboardOptions.pollIntervalLabel') }}</label>
          <NumericTextInput
            v-model="pollIntervalMs"
            :min="1000"
            :max="60000"
            required
            placeholder="1000"
            :external-error="showErr('pollIntervalMs')"
            @blur="touched.pollIntervalMs = true"
          />
          <p class="mt-1 text-[11px] text-slate-500">
            {{ t('siteAdmin.dashboardOptions.pollIntervalHint') }}
          </p>
        </div>

        <!-- Tile Scale / Density -->
        <div v-if="!defaultOnly" class="space-y-2 rounded-xl border border-slate-800 bg-slate-950/60 p-3.5">
          <p class="text-xs font-semibold text-slate-200">
            {{ t('siteAdmin.dashboardOptions.tileScaleTitle') }}
          </p>
          <div class="grid grid-cols-3 gap-1.5">
            <button
              v-for="opt in densityOptions"
              :key="opt.value"
              type="button"
              class="rounded-lg border px-2 py-2 text-center transition"
              :class="
                density === opt.value
                  ? 'border-amber-500/70 bg-amber-500/15 text-amber-200'
                  : 'border-slate-800 bg-slate-900/80 text-slate-300 hover:border-slate-700'
              "
              @click="density = opt.value"
            >
              <span class="block text-xs font-semibold">{{ opt.label }}</span>
              <span class="mt-0.5 block text-[10px] text-slate-400">{{ opt.sub }}</span>
            </button>
          </div>
        </div>

        <div class="space-y-1">
          <label class="inline-flex items-center gap-2 text-xs text-slate-300">
            <input v-model="isDefault" type="checkbox" /> {{ t('siteAdmin.dashboardOptions.setAsDefault') }}
          </label>
          <p class="text-[11px] text-slate-500">
            {{ t('siteAdmin.dashboardOptions.defaultHint') }}
          </p>
        </div>
      </div>

      <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
        <button
          type="button"
          class="h-9 rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 hover:bg-slate-800"
          @click="emit('close')"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <button
          type="submit"
          class="h-9 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 hover:bg-amber-400"
        >
          {{ submitLabel || t('common.actions.save') }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
