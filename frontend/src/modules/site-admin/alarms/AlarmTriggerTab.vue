<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Mail, Save, X } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import NumericTextInput from '../../../components/NumericTextInput.vue'
import RegisterPicker from '../../../components/RegisterPicker.vue'
import type { SiteMember } from '../../../types/iam'
import type {
  AlarmCondition,
  AlarmSeverity,
  RegisterMapping,
  WebviewDevice,
} from '../../../types/webview'

export type TriggerErrorField = 'name' | 'mappingId' | 'threshold' | 'deadband' | 'holdSec' | 'pollSec'

const props = defineProps<{
  isCreateMode: boolean
  saving: boolean
  devices: WebviewDevice[]
  mappings: RegisterMapping[]
  members: SiteMember[]
  boundMapping: RegisterMapping | null
  boundUnit: string
  needsDeadband: boolean
  submitted: boolean
  touched: Record<string, boolean>
  triggerErrors: Record<TriggerErrorField, string | null>
  emailErr: string | null
}>()

const emit = defineEmits<{
  submit: []
  'add-emails': []
  touch: [field: TriggerErrorField]
}>()

const name = defineModel<string>('name', { required: true })
const mappingId = defineModel<string>('mappingId', { required: true })
const condition = defineModel<AlarmCondition>('condition', { required: true })
const threshold = defineModel<string>('threshold', { required: true })
const deadband = defineModel<string>('deadband', { required: true })
const holdSec = defineModel<string>('holdSec', { required: true })
const pollSec = defineModel<string>('pollSec', { required: true })
const severity = defineModel<AlarmSeverity>('severity', { required: true })
const emails = defineModel<string[]>('emails', { required: true })
const emailDraft = defineModel<string>('emailDraft', { required: true })
const notifyOnClear = defineModel<boolean>('notifyOnClear', { required: true })
const active = defineModel<boolean>('active', { required: true })

const { t } = useI18n()

const ALARM_SEVERITY_OPTIONS = computed<SelectOption<AlarmSeverity>[]>(() => [
  { value: 'CRITICAL', label: t('operator.alarms.filters.critical') },
  { value: 'WARNING', label: t('operator.alarms.filters.warning') },
  { value: 'INFO', label: t('operator.alarms.filters.info') },
])

const ALARM_CONDITION_OPTIONS = computed<SelectOption<AlarmCondition>[]>(() => [
  { value: 'GT', label: t('siteAdmin.webviewManage.options.condGT') },
  { value: 'GTE', label: t('siteAdmin.webviewManage.options.condGTE') },
  { value: 'LT', label: t('siteAdmin.webviewManage.options.condLT') },
  { value: 'LTE', label: t('siteAdmin.webviewManage.options.condLTE') },
  { value: 'EQ', label: t('siteAdmin.webviewManage.options.condEQ') },
  { value: 'NEQ', label: t('siteAdmin.webviewManage.options.condNEQ') },
])

function showErr(field: TriggerErrorField): string | null {
  return props.submitted || props.touched[field] ? props.triggerErrors[field] : null
}

const availableMembers = computed(() =>
  props.members.filter((m) => !emails.value.includes(m.email.toLowerCase())),
)

function addMemberEmailQuick(email: string) {
  const norm = email.trim().toLowerCase()
  if (!norm || emails.value.includes(norm) || emails.value.length >= 50) return
  emails.value = [...emails.value, norm]
}

function removeEmail(email: string) {
  emails.value = emails.value.filter((e) => e !== email)
}
</script>

<template>
  <form
    id="alarm-rule-form"
    novalidate
    class="grid gap-5 xl:grid-cols-12"
    @submit.prevent="emit('submit')"
  >
    <!-- Left: Condition & Threshold -->
    <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-7">
      <div class="grid items-end gap-3 sm:grid-cols-2">
        <div>
          <label for="alarm-rule-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.ruleNameLabel') }}
          </label>
          <input
            id="alarm-rule-name"
            v-model="name"
            maxlength="120"
            :placeholder="t('siteAdmin.webviewManage.alarms.modal.ruleNamePlaceholder')"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
            :class="showErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
            @blur="emit('touch', 'name')"
          />
          <p v-if="showErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showErr('name') }}</p>
        </div>
        <div>
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.severityLabel') }}
          </label>
          <CustomSelect
            v-model="severity"
            :options="ALARM_SEVERITY_OPTIONS"
            :aria-label="t('siteAdmin.webviewManage.alarms.modal.severityAria')"
            trigger-class="min-h-[40px] sm:min-h-[36px]"
          />
        </div>
      </div>

      <div>
        <RegisterPicker
          v-model="mappingId"
          :devices="devices"
          :mappings="mappings"
          :register-label="t('siteAdmin.webviewManage.alarms.modal.monitoredRegisterLabel')"
          :placeholder="t('siteAdmin.webviewManage.alarms.modal.monitoredRegisterPlaceholder')"
        />
        <p v-if="showErr('mappingId')" role="alert" class="mt-1 text-[11px] text-rose-400">
          {{ showErr('mappingId') }}
        </p>
        <i18n-t
          v-if="boundMapping"
          keypath="siteAdmin.webviewManage.alarms.modal.evaluatedInUnits"
          tag="p"
          class="mt-1.5 text-[11px] text-slate-400"
        >
          <template #unit>
            <span class="font-mono text-slate-200">{{ boundMapping.protocolAttributes?.unit || t('siteAdmin.widgetEditor.none') }}</span>
          </template>
          <template #precision>
            <span class="font-mono text-slate-200">{{ boundMapping.protocolAttributes?.precision ?? 0 }}</span>
          </template>
        </i18n-t>
      </div>

      <div class="grid items-end gap-3 md:grid-cols-3">
        <div>
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.conditionLabel') }}
          </label>
          <CustomSelect
            v-model="condition"
            :options="ALARM_CONDITION_OPTIONS"
            :aria-label="t('siteAdmin.webviewManage.alarms.modal.conditionAria')"
            trigger-class="min-h-[40px] sm:min-h-[36px]"
          />
        </div>
        <div>
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.thresholdLabel') }}{{ boundUnit ? ` (${boundUnit})` : '' }}
          </label>
          <NumericTextInput
            v-model="threshold"
            allow-decimal
            allow-negative
            required
            placeholder="80.0"
            input-class="h-10 bg-slate-950 sm:h-9"
            :external-error="showErr('threshold')"
            @blur="emit('touch', 'threshold')"
          />
        </div>
        <div v-if="needsDeadband">
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.deadbandLabel') }}{{ boundUnit ? ` (${boundUnit})` : '' }}
          </label>
          <NumericTextInput
            v-model="deadband"
            allow-decimal
            :min="0"
            placeholder="0"
            input-class="h-10 bg-slate-950 sm:h-9"
            :external-error="showErr('deadband')"
            @blur="emit('touch', 'deadband')"
          />
        </div>
      </div>

      <div class="grid items-end gap-3 sm:grid-cols-2">
        <div>
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.holdTimeLabel') }}
          </label>
          <NumericTextInput
            v-model="holdSec"
            :min="0"
            :max="86400"
            placeholder="0"
            input-class="h-10 bg-slate-950 sm:h-9"
            :external-error="showErr('holdSec')"
            @blur="emit('touch', 'holdSec')"
          />
        </div>
        <div>
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.modal.pollIntervalLabel') }}
          </label>
          <NumericTextInput
            v-model="pollSec"
            :min="1"
            :max="3600"
            required
            placeholder="10"
            input-class="h-10 bg-slate-950 sm:h-9"
            :external-error="showErr('pollSec')"
            @blur="emit('touch', 'pollSec')"
          />
        </div>
      </div>

      <label v-if="!isCreateMode" class="inline-flex min-h-[36px] items-center gap-2 pt-1 text-xs text-slate-300 sm:min-h-0">
        <input v-model="active" type="checkbox" />
        {{ t('siteAdmin.webviewManage.alarms.modal.ruleActive') }}
      </label>
    </section>

    <!-- Right: Notification Recipients -->
    <section class="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-5 xl:self-start">
      <div class="flex items-center justify-between gap-2">
        <label for="alarm-email-draft" class="text-xs font-medium text-slate-200">
          {{ t('siteAdmin.webviewManage.alarms.modal.emailRecipientsLabel') }}
        </label>
        <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-500">{{ emails.length }} / 50</span>
      </div>

      <div class="flex items-center gap-2">
        <input
          id="alarm-email-draft"
          v-model="emailDraft"
          type="text"
          :placeholder="t('siteAdmin.webviewManage.alarms.modal.emailInputPlaceholder')"
          class="h-10 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9"
          @keydown.enter.prevent="emit('add-emails')"
        />
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9"
          @click="emit('add-emails')"
        >
          {{ t('siteAdmin.webviewManage.alarms.modal.addEmailButton') }}
        </button>
      </div>

      <p v-if="emailErr" role="alert" class="text-[11px] text-rose-300">{{ emailErr }}</p>

      <ul
        v-if="emails.length > 0"
        class="max-h-60 divide-y divide-slate-800/80 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950/60"
      >
        <li
          v-for="email in emails"
          :key="email"
          class="flex items-center justify-between gap-2 px-3 py-2 text-xs"
        >
          <span class="flex min-w-0 items-center gap-2 text-slate-200">
            <Mail class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
            <span class="truncate font-mono" :title="email">{{ email }}</span>
          </span>
          <button
            type="button"
            class="-mr-1 inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-rose-500/15 hover:text-rose-300 sm:mr-0 sm:h-7 sm:w-7"
            :title="t('siteAdmin.webviewManage.alarms.modal.removeEmailTitle', { email })"
            :aria-label="t('siteAdmin.webviewManage.alarms.modal.removeEmailTitle', { email })"
            @click="removeEmail(email)"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </li>
      </ul>
      <p v-else class="rounded-lg border border-dashed border-slate-800 px-3 py-3 text-center text-[11px] text-slate-500">
        {{ t('siteAdmin.webviewManage.alarms.modal.noEmailRecipients') }}
      </p>

      <div v-if="availableMembers.length > 0" class="border-t border-slate-800 pt-2.5">
        <p class="mb-1.5 text-[10px] uppercase tracking-wider text-slate-500">
          {{ t('siteAdmin.webviewManage.alarms.modal.quickAddMember') }}
        </p>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="m in availableMembers"
            :key="m.userId"
            type="button"
            :title="m.email"
            class="inline-flex min-h-[34px] max-w-full items-center truncate rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1 text-[11px] text-slate-300 transition hover:border-sky-500/40 hover:bg-slate-800 hover:text-white sm:min-h-0 sm:px-2 sm:py-0.5"
            @click="addMemberEmailQuick(m.email)"
          >
            <span class="truncate">+ {{ m.email }}</span>
          </button>
        </div>
      </div>

      <div class="border-t border-slate-800 pt-3">
        <label class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
          <input v-model="notifyOnClear" type="checkbox" />
          {{ t('siteAdmin.webviewManage.alarms.modal.notifyOnClear') }}
        </label>
      </div>
    </section>

    <!-- Mobile / Stacked Save Bar -->
    <div class="flex justify-end xl:hidden">
      <button
        type="submit"
        :disabled="saving"
        class="inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9 sm:w-auto"
      >
        <Save class="h-3.5 w-3.5" aria-hidden="true" />
        {{
          saving
            ? t('siteAdmin.webviewManage.alarms.emailTemplate.saving')
            : isCreateMode
              ? t('siteAdmin.webviewManage.alarms.addButton')
              : t('siteAdmin.webviewManage.saveChanges')
        }}
      </button>
    </div>
  </form>
</template>
