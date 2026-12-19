<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Save, Send } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import { apiRequest } from '../../../services/api'
import { useAuthStore } from '../../../stores/auth'
import { useToastStore } from '../../../stores/toast'
import type { AlarmCondition, AlarmSeverity } from '../../../types/webview'
import {
  EUROPE_TIMEZONES,
  buildAlarmEmailPreview,
} from './templateUtils'

const props = defineProps<{
  siteId: string
  siteName: string
  isCreateMode: boolean
  saving: boolean
  registerMappingId: string
  ruleName: string
  condition: AlarmCondition
  threshold: string
  holdSeconds: string
  severity: AlarmSeverity
  notifyOnClear: boolean
  boundDeviceName: string
  boundRegisterName: string
  boundUnit: string
  subjectError: string | null
  bodyError: string | null
  hasEmailError: boolean
}>()

const emit = defineEmits<{
  save: []
}>()

const emailTab = defineModel<'TRIGGER' | 'CLEAR'>('emailTab', { required: true })
const subjectTemplate = defineModel<string>('subjectTemplate', { required: true })
const bodyTemplate = defineModel<string>('bodyTemplate', { required: true })
const clearSubjectTemplate = defineModel<string>('clearSubjectTemplate', { required: true })
const clearBodyTemplate = defineModel<string>('clearBodyTemplate', { required: true })
const timezone = defineModel<string>('timezone', { required: true })
const includeDetails = defineModel<boolean>('includeDetails', { required: true })

const { t } = useI18n()
const auth = useAuthStore()
const toast = useToastStore()

const subjectInputRef = ref<HTMLInputElement | null>(null)
const bodyInputRef = ref<HTMLTextAreaElement | null>(null)
const activeField = ref<'subject' | 'body'>('body')

const testRecipient = ref('')
const sendingTest = ref(false)
const cooldownSec = ref(0)
let cooldownTimer: ReturnType<typeof setInterval> | null = null

const timezoneOptions = computed<SelectOption<string>[]>(() =>
  EUROPE_TIMEZONES.map((tz) => ({ value: tz, label: tz })),
)

const currentSubject = computed({
  get: () => (emailTab.value === 'CLEAR' ? clearSubjectTemplate.value : subjectTemplate.value),
  set: (v: string) => {
    if (emailTab.value === 'CLEAR') clearSubjectTemplate.value = v
    else subjectTemplate.value = v
  },
})

const currentBody = computed({
  get: () => (emailTab.value === 'CLEAR' ? clearBodyTemplate.value : bodyTemplate.value),
  set: (v: string) => {
    if (emailTab.value === 'CLEAR') clearBodyTemplate.value = v
    else bodyTemplate.value = v
  },
})

interface VarGroup {
  id: 'value' | 'time' | 'context'
  vars: string[]
}

const variableGroups = computed<VarGroup[]>(() => [
  {
    id: 'value',
    vars: ['value', 'value_number', 'unit', 'delta'],
  },
  {
    id: 'time',
    vars:
      emailTab.value === 'CLEAR'
        ? ['occurred_at', 'triggered_at', 'cleared_at', 'duration', 'hold_seconds', 'occurred_at_utc', 'triggered_at_utc']
        : ['occurred_at', 'triggered_at', 'duration', 'hold_seconds', 'occurred_at_utc', 'triggered_at_utc'],
  },
  {
    id: 'context',
    vars: ['site_name', 'device_name', 'register_name', 'rule_name', 'severity', 'condition', 'threshold', 'state', 'timezone'],
  },
])

function insertVariable(varName: string) {
  const token = `{{${varName}}}`
  const isSubj = activeField.value === 'subject'
  const el = isSubj ? subjectInputRef.value : bodyInputRef.value
  const current = isSubj ? currentSubject.value : currentBody.value

  if (el && typeof el.selectionStart === 'number' && typeof el.selectionEnd === 'number') {
    const start = el.selectionStart
    const end = el.selectionEnd
    const next = current.slice(0, start) + token + current.slice(end)
    if (isSubj) currentSubject.value = next
    else currentBody.value = next
    void nextTick(() => {
      el.focus()
      const pos = start + token.length
      el.setSelectionRange(pos, pos)
    })
    return
  }

  const next = current ? `${current}${current.endsWith(' ') || current.endsWith('\n') ? '' : ' '}${token}` : token
  if (isSubj) currentSubject.value = next
  else currentBody.value = next
}

const preview = computed(() =>
  buildAlarmEmailPreview({
    isClear: emailTab.value === 'CLEAR',
    condition: props.condition,
    severity: props.severity,
    threshold: props.threshold,
    holdSeconds: props.holdSeconds,
    unit: props.boundUnit,
    timezone: timezone.value,
    siteName: props.siteName,
    deviceName: props.boundDeviceName,
    registerName: props.boundRegisterName,
    ruleName: props.ruleName,
    subjectTemplate: currentSubject.value,
    bodyTemplate: currentBody.value,
    includeDetails: includeDetails.value,
  }),
)

function startCooldown(seconds = 30) {
  cooldownSec.value = seconds
  if (cooldownTimer) clearInterval(cooldownTimer)
  cooldownTimer = setInterval(() => {
    if (cooldownSec.value <= 1) {
      cooldownSec.value = 0
      if (cooldownTimer) {
        clearInterval(cooldownTimer)
        cooldownTimer = null
      }
    } else {
      cooldownSec.value -= 1
    }
  }, 1000)
}

const canSendTest = computed(() =>
  Boolean(props.registerMappingId && !sendingTest.value && cooldownSec.value === 0 && !props.hasEmailError),
)

async function sendTestEmail() {
  if (!canSendTest.value) return
  sendingTest.value = true
  try {
    const parsedThresh = Number(props.threshold)
    const parsedHold = Number(props.holdSeconds || '0')
    const res = await apiRequest<{ sentTo: string }>(
      `/api/v1/webview/sites/${props.siteId}/operator/alarm-rules/test-email`,
      {
        method: 'POST',
        body: JSON.stringify({
          registerMappingId: props.registerMappingId,
          ruleName: props.ruleName.trim(),
          condition: props.condition,
          threshold: Number.isFinite(parsedThresh) ? parsedThresh : 0,
          holdSeconds: Number.isFinite(parsedHold) ? Math.max(0, Math.round(parsedHold)) : 0,
          severity: props.severity,
          mode: props.notifyOnClear ? emailTab.value : 'TRIGGER',
          recipientEmail: testRecipient.value.trim() || undefined,
          emailSubjectTemplate: subjectTemplate.value,
          emailBodyTemplate: bodyTemplate.value,
          clearEmailSubjectTemplate: clearSubjectTemplate.value,
          clearEmailBodyTemplate: clearBodyTemplate.value,
          emailTimezone: timezone.value,
          emailIncludeDetails: includeDetails.value,
        }),
      },
    )
    startCooldown(30)
    toast.success(t('siteAdmin.webviewManage.alarms.emailTemplate.testSentToast', { email: res.sentTo }))
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    const waitMatch = msg.match(/wait (\d+) seconds/i)
    if (waitMatch) {
      startCooldown(Number(waitMatch[1]))
    }
    toast.error(err, t('siteAdmin.webviewManage.alarms.emailTemplate.testFailedToast'))
  } finally {
    sendingTest.value = false
  }
}

onUnmounted(() => {
  if (cooldownTimer) clearInterval(cooldownTimer)
})
</script>

<template>
  <div class="grid gap-5 xl:grid-cols-12">
    <!-- Left: Template Editor -->
    <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-7">
      <p class="text-xs text-slate-400">
        {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sectionHint') }}
      </p>

      <!-- Trigger / Clear Sub-Tabs + Europe Timezone Selector -->
      <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end sm:justify-between">
        <div
          v-if="notifyOnClear"
          role="tablist"
          class="inline-flex self-start rounded-lg border border-slate-800 bg-slate-950 p-0.5"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="emailTab === 'TRIGGER'"
            class="inline-flex h-9 items-center rounded-md px-3 text-xs font-medium transition sm:h-8"
            :class="
              emailTab === 'TRIGGER'
                ? 'bg-amber-500/20 text-amber-200'
                : 'text-slate-400 hover:text-slate-200'
            "
            @click="emailTab = 'TRIGGER'"
          >
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.triggerTab') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="emailTab === 'CLEAR'"
            class="inline-flex h-9 items-center rounded-md px-3 text-xs font-medium transition sm:h-8"
            :class="
              emailTab === 'CLEAR'
                ? 'bg-emerald-500/20 text-emerald-200'
                : 'text-slate-400 hover:text-slate-200'
            "
            @click="emailTab = 'CLEAR'"
          >
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.clearTab') }}
          </button>
        </div>

        <div class="w-full sm:w-56">
          <label class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.timezoneLabel') }}
          </label>
          <CustomSelect
            v-model="timezone"
            :options="timezoneOptions"
            :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.timezoneAria')"
            trigger-class="min-h-[40px] sm:min-h-[36px]"
          />
        </div>
      </div>

      <!-- Subject -->
      <div>
        <div class="mb-1 flex items-center justify-between gap-2">
          <label for="alarm-email-subject" class="min-w-0 text-xs font-medium text-slate-300">
            {{
              emailTab === 'CLEAR'
                ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearSubjectLabel')
                : t('siteAdmin.webviewManage.alarms.emailTemplate.subjectLabel')
            }}
          </label>
          <span class="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">{{ currentSubject.length }} / 200</span>
        </div>
        <input
          id="alarm-email-subject"
          ref="subjectInputRef"
          v-model="currentSubject"
          maxlength="200"
          :placeholder="
            emailTab === 'CLEAR'
              ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearSubjectPlaceholder')
              : t('siteAdmin.webviewManage.alarms.emailTemplate.subjectPlaceholder')
          "
          class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white placeholder-slate-500 sm:h-9"
          :class="subjectError ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
          @focus="activeField = 'subject'"
        />
        <p v-if="subjectError" role="alert" class="mt-1 text-[11px] text-rose-400">{{ subjectError }}</p>
      </div>

      <!-- Body -->
      <div>
        <div class="mb-1 flex items-center justify-between gap-2">
          <label for="alarm-email-body" class="min-w-0 text-xs font-medium text-slate-300">
            {{
              emailTab === 'CLEAR'
                ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearBodyLabel')
                : t('siteAdmin.webviewManage.alarms.emailTemplate.bodyLabel')
            }}
          </label>
          <span class="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">{{ currentBody.length }} / 4000</span>
        </div>
        <textarea
          id="alarm-email-body"
          ref="bodyInputRef"
          v-model="currentBody"
          rows="8"
          maxlength="4000"
          :placeholder="
            emailTab === 'CLEAR'
              ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearBodyPlaceholder')
              : t('siteAdmin.webviewManage.alarms.emailTemplate.bodyPlaceholder')
          "
          class="w-full rounded-lg border bg-slate-950 px-3 py-2.5 font-mono text-xs leading-relaxed text-white placeholder-slate-500"
          :class="bodyError ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
          @focus="activeField = 'body'"
        />
        <p v-if="bodyError" role="alert" class="mt-1 text-[11px] text-rose-400">{{ bodyError }}</p>
      </div>

      <!-- Grouped Variable Chips -->
      <div class="space-y-2.5 rounded-lg border border-slate-800 bg-slate-950/60 p-3.5">
        <p class="text-[11px] font-medium text-slate-300">
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.variablesHint') }}
        </p>
        <div v-for="grp in variableGroups" :key="grp.id" class="space-y-1.5">
          <p class="text-[10px] uppercase tracking-wider text-slate-500">
            {{ t(`siteAdmin.webviewManage.alarms.emailTemplate.varGroups.${grp.id}`) }}
          </p>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="v in grp.vars"
              :key="v"
              type="button"
              :title="t(`siteAdmin.webviewManage.alarms.emailTemplate.vars.${v}`)"
              class="inline-flex min-h-[32px] items-center rounded-md border border-slate-700 bg-slate-900 px-2.5 py-1 font-mono text-[11px] text-sky-300 transition hover:border-sky-500/50 hover:bg-sky-500/10 hover:text-sky-200 sm:min-h-0 sm:px-2 sm:py-0.5"
              @mousedown.prevent
              @click="insertVariable(v)"
            >
              {{ `\{\{${v}\}\}` }}
            </button>
          </div>
        </div>
      </div>

      <!-- Options -->
      <div class="pt-1">
        <label class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
          <input v-model="includeDetails" type="checkbox" />
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.includeDetailsLabel') }}
        </label>
      </div>
    </section>

    <!-- Right: Live Email Preview & Send Test -->
    <aside class="space-y-4 xl:sticky xl:top-0 xl:col-span-5 xl:self-start">
      <section class="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <div class="flex items-center justify-between gap-2">
          <h2 class="min-w-0 truncate text-sm font-semibold text-white">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.previewTitle') }}
          </h2>
          <span class="shrink-0 font-mono text-[11px] text-slate-400">{{ timezone }}</span>
        </div>

        <div class="rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-xs">
          <span class="text-[10px] uppercase tracking-wider text-slate-500">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.previewSubject') }}
          </span>
          <p class="mt-0.5 break-words font-medium text-white">{{ preview.subject }}</p>
        </div>

        <!-- Email client preview isolated from html.light slate inversion via explicit hex tokens -->
        <div class="overflow-hidden rounded-xl border border-[#cbd5e1] bg-[#ffffff] text-[#0f172a] shadow-lg">
          <div class="h-1.5 w-full" :style="{ backgroundColor: preview.color }" />
          <div class="space-y-3 p-4 sm:p-5">
            <p class="text-[11px] font-bold uppercase tracking-wider text-[#64748b]">WireDeck</p>
            <p class="break-words text-base font-bold text-[#0f172a]">{{ preview.title }}</p>

            <p
              v-if="preview.body"
              class="whitespace-pre-line break-words text-xs leading-relaxed text-[#334155]"
            >
              {{ preview.body }}
            </p>

            <div v-if="preview.fields.length > 0" class="rounded-lg border border-[#e2e8f0] bg-[#f8fafc] px-3 py-2">
              <div
                v-for="([k, v], idx) in preview.fields"
                :key="idx"
                class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 py-1 text-xs"
              >
                <span class="min-w-0 text-[#64748b]">{{ k }}</span>
                <span class="ml-auto min-w-0 break-words text-right font-semibold text-[#0f172a]">{{ v }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <section class="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <div>
          <h2 class="text-sm font-semibold text-white">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionTitle') }}
          </h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionHint') }}
          </p>
        </div>

        <div class="space-y-2.5">
          <input
            v-model="testRecipient"
            type="email"
            maxlength="254"
            :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionTitle')"
            :placeholder="
              t('siteAdmin.webviewManage.alarms.emailTemplate.testRecipientPlaceholder', {
                email: auth.user?.email || '',
              })
            "
            class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9"
          />
          <button
            type="button"
            :disabled="!canSendTest"
            class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9"
            @click="sendTestEmail"
          >
            <Send class="h-3.5 w-3.5" aria-hidden="true" />
            <template v-if="sendingTest">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sendingTest') }}
            </template>
            <template v-else-if="cooldownSec > 0">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testCooldown', { sec: cooldownSec }) }}
            </template>
            <template v-else>
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sendTestButton') }}
            </template>
          </button>
        </div>
      </section>
    </aside>

    <!-- Mobile / Stacked Save Bar -->
    <div class="flex justify-end xl:hidden">
      <button
        type="button"
        :disabled="saving"
        class="inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9 sm:w-auto"
        @click="emit('save')"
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
  </div>
</template>
