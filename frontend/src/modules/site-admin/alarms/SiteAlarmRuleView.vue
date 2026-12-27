<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, Bell, Mail, Save } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { SiteMember } from '../../../types/iam'
import type {
  AlarmCondition,
  AlarmRule,
  AlarmSeverity,
  RegisterMapping,
  WebviewDevice,
} from '../../../types/webview'
import {
  firstError,
  validateIntegerRange,
  validateNumberRange,
  validateRequiredText,
} from '../../../utils/validation'
import AlarmTriggerTab, { type TriggerErrorField } from './AlarmTriggerTab.vue'
import AlarmEmailTab from './AlarmEmailTab.vue'
import {
  EUROPE_TIMEZONES,
  defaultEuropeTimezone,
  formatTemplateIssue,
  parseRecipientEmails,
  validateTemplateSyntax,
} from './templateUtils'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const siteId = computed(() => String(route.params.siteId || ''))
const ruleId = computed(() => (typeof route.params.ruleId === 'string' ? route.params.ruleId : ''))
const isCreateMode = computed(() => !ruleId.value)
const site = computed(() => siteStore.byId(siteId.value))
const siteName = computed(() => (site.value ? siteStore.displayName(site.value) : siteId.value))
const backRoute = computed(() => `/sites/${siteId.value}/manage/webview?tab=alarms`)

type MainTab = 'trigger' | 'email'
const mainTab = ref<MainTab>(route.query.tab === 'email' ? 'email' : 'trigger')

const loading = ref(true)
const saving = ref(false)
const notFound = ref(false)
const loadedRule = ref<AlarmRule | null>(null)

const devices = ref<WebviewDevice[]>([])
const mappings = ref<RegisterMapping[]>([])
const members = ref<SiteMember[]>([])

const deviceMap = computed<Record<string, WebviewDevice>>(() => {
  const map: Record<string, WebviewDevice> = {}
  for (const d of devices.value) map[d.id] = d
  return map
})

const mappingMap = computed<Record<string, RegisterMapping>>(() => {
  const map: Record<string, RegisterMapping> = {}
  for (const m of mappings.value) map[m.id] = m
  return map
})

// Trigger / rule form state
const alarmName = ref('')
const alarmMappingId = ref('')
const alarmCondition = ref<AlarmCondition>('GT')
const alarmThreshold = ref('0')
const alarmDeadband = ref('0')
const alarmHoldSec = ref('0')
const alarmPollSec = ref('10')
const alarmSeverity = ref<AlarmSeverity>('WARNING')
const alarmEmails = ref<string[]>([])
const alarmEmailDraft = ref('')
const alarmEmailErr = ref<string | null>(null)
const alarmNotifyOnClear = ref(false)
const alarmActive = ref(true)
const submitted = ref(false)
const touched = ref<Record<string, boolean>>({})

// Email template state
const emailTab = ref<'TRIGGER' | 'CLEAR'>('TRIGGER')
const subjectTemplate = ref('')
const bodyTemplate = ref('')
const clearSubjectTemplate = ref('')
const clearBodyTemplate = ref('')
const timezone = ref(defaultEuropeTimezone())
const includeDetails = ref(true)
const cooldownSec = ref(0)
let cooldownTimer: ReturnType<typeof setInterval> | null = null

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

const boundMapping = computed(() => (alarmMappingId.value ? mappingMap.value[alarmMappingId.value] ?? null : null))
const boundDeviceName = computed(() => {
  const m = boundMapping.value
  if (m?.deviceId && deviceMap.value[m.deviceId]) return deviceMap.value[m.deviceId].name
  return loadedRule.value?.deviceName || ''
})
const boundRegisterName = computed(() => boundMapping.value?.name || loadedRule.value?.registerName || '')
const boundUnit = computed(() => boundMapping.value?.protocolAttributes?.unit || loadedRule.value?.unit || '')
const needsDeadband = computed(() => alarmCondition.value !== 'EQ' && alarmCondition.value !== 'NEQ')

const triggerErrors = computed<Record<TriggerErrorField, string | null>>(() => ({
  name: validateRequiredText(alarmName.value, t('siteAdmin.webviewManage.alarms.modal.ruleNameField'), { min: 1, max: 120 }),
  mappingId: alarmMappingId.value ? null : t('siteAdmin.webviewManage.alarms.modal.selectRegisterError'),
  threshold: validateNumberRange(alarmThreshold.value, t('siteAdmin.webviewManage.alarms.modal.thresholdField'), undefined, undefined, { required: true }),
  deadband: needsDeadband.value
    ? validateNumberRange(alarmDeadband.value || '0', t('siteAdmin.webviewManage.alarms.modal.deadbandField'), 0, undefined, { required: false })
    : null,
  holdSec: validateIntegerRange(alarmHoldSec.value || '0', t('siteAdmin.webviewManage.alarms.modal.holdTimeField'), 0, 86400, { required: false }),
  pollSec: validateIntegerRange(alarmPollSec.value || '10', t('siteAdmin.webviewManage.alarms.modal.pollIntervalField'), 1, 3600, { required: true }),
}))

const hasTriggerErrors = computed(() => Boolean(firstError(triggerErrors.value) || alarmEmailErr.value))

const triggerSubjectErr = computed(() => formatTemplateIssue(validateTemplateSyntax(subjectTemplate.value, 200), t))
const triggerBodyErr = computed(() => formatTemplateIssue(validateTemplateSyntax(bodyTemplate.value, 4000), t))
const clearSubjectErr = computed(() => formatTemplateIssue(validateTemplateSyntax(clearSubjectTemplate.value, 200), t))
const clearBodyErr = computed(() => formatTemplateIssue(validateTemplateSyntax(clearBodyTemplate.value, 4000), t))

const subjectError = computed(() =>
  alarmNotifyOnClear.value && emailTab.value === 'CLEAR' ? clearSubjectErr.value : triggerSubjectErr.value,
)
const bodyError = computed(() =>
  alarmNotifyOnClear.value && emailTab.value === 'CLEAR' ? clearBodyErr.value : triggerBodyErr.value,
)
const firstEmailError = computed(() => {
  const trig = triggerSubjectErr.value || triggerBodyErr.value
  if (trig) return trig
  if (!alarmNotifyOnClear.value) return null
  return clearSubjectErr.value || clearBodyErr.value
})

function addAlarmEmailsFromDraft() {
  alarmEmailErr.value = null
  if (!alarmEmailDraft.value.trim()) return
  const { next, invalid } = parseRecipientEmails(alarmEmailDraft.value, alarmEmails.value)
  alarmEmails.value = next
  if (invalid.length > 0) {
    alarmEmailErr.value = t('siteAdmin.webviewManage.alarms.modal.invalidEmailList', { list: invalid.join(', ') })
    alarmEmailDraft.value = invalid.join(', ')
  } else {
    alarmEmailDraft.value = ''
  }
}

function hydrateCreateDefaults() {
  loadedRule.value = null
  notFound.value = false
  alarmName.value = ''
  alarmMappingId.value = mappings.value[0]?.id || ''
  alarmCondition.value = 'GT'
  alarmThreshold.value = '0'
  alarmDeadband.value = '0'
  alarmHoldSec.value = '0'
  alarmPollSec.value = '10'
  alarmSeverity.value = 'WARNING'
  alarmEmails.value = []
  alarmEmailDraft.value = ''
  alarmEmailErr.value = null
  alarmNotifyOnClear.value = false
  emailTab.value = 'TRIGGER'
  alarmActive.value = true
  subjectTemplate.value = ''
  bodyTemplate.value = ''
  clearSubjectTemplate.value = ''
  clearBodyTemplate.value = ''
  timezone.value = defaultEuropeTimezone()
  includeDetails.value = true
  submitted.value = false
  touched.value = {}
}

function hydrateFromRule(r: AlarmRule) {
  loadedRule.value = r
  notFound.value = false
  alarmName.value = r.name
  alarmMappingId.value = r.registerMappingId
  alarmCondition.value = r.condition
  alarmThreshold.value = String(r.threshold)
  alarmDeadband.value = String(r.clearDeadband)
  alarmHoldSec.value = String(r.holdSeconds)
  alarmPollSec.value = String(r.pollIntervalSeconds)
  alarmSeverity.value = r.severity
  alarmEmails.value = [...(r.notifyEmails || [])]
  alarmEmailDraft.value = ''
  alarmEmailErr.value = null
  alarmNotifyOnClear.value = r.notifyOnClear
  if (!r.notifyOnClear) emailTab.value = 'TRIGGER'
  alarmActive.value = r.isActive
  subjectTemplate.value = r.emailSubjectTemplate || ''
  bodyTemplate.value = r.emailBodyTemplate || ''
  clearSubjectTemplate.value = r.clearEmailSubjectTemplate || ''
  clearBodyTemplate.value = r.clearEmailBodyTemplate || ''
  timezone.value = EUROPE_TIMEZONES.includes(r.emailTimezone) ? r.emailTimezone : defaultEuropeTimezone()
  includeDetails.value = r.emailIncludeDetails ?? true
  submitted.value = false
  touched.value = {}
}

async function loadData() {
  loading.value = true
  notFound.value = false
  try {
    if (siteStore.sites.length === 0) {
      await siteStore.fetchSites()
    }
    if (isCreateMode.value && site.value?.scopeType === 'PORTAL') {
      await router.replace(backRoute.value)
      return
    }
    const [dRes, mRes, memRes, rulesRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ members: SiteMember[] }>(`/api/v1/iam/sites/${siteId.value}/operator/members`).catch(() => ({ members: [] })),
      isCreateMode.value
        ? Promise.resolve({ rules: [] as AlarmRule[] })
        : apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    members.value = memRes.members || []

    if (isCreateMode.value) {
      hydrateCreateDefaults()
    } else {
      const found = (rulesRes.rules || []).find((item) => item.id === ruleId.value) ?? null
      if (found) {
        hydrateFromRule(found)
      } else {
        loadedRule.value = null
        notFound.value = true
      }
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.toasts.loadFailed'))
    if (!isCreateMode.value) {
      loadedRule.value = null
      notFound.value = true
    }
  } finally {
    loading.value = false
  }
}

function switchMainTab(tab: MainTab) {
  mainTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
}

async function saveRule() {
  if (saving.value) return
  submitted.value = true

  if (alarmEmailDraft.value.trim()) {
    addAlarmEmailsFromDraft()
    if (alarmEmailErr.value) {
      mainTab.value = 'trigger'
      toast.error(alarmEmailErr.value, t('siteAdmin.members.validationErrorTitle'))
      return
    }
  }

  const trigErr = firstError(triggerErrors.value)
  if (trigErr) {
    mainTab.value = 'trigger'
    toast.error(trigErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }

  if (firstEmailError.value) {
    mainTab.value = 'email'
    if (alarmNotifyOnClear.value && (clearSubjectErr.value || clearBodyErr.value)) {
      emailTab.value = 'CLEAR'
    } else {
      emailTab.value = 'TRIGGER'
    }
    toast.error(firstEmailError.value, t('siteAdmin.members.validationErrorTitle'))
    return
  }

  const deadband = needsDeadband.value ? Number(alarmDeadband.value || '0') : 0
  const safeClearSubject =
    !clearSubjectErr.value ? clearSubjectTemplate.value.trim() : loadedRule.value?.clearEmailSubjectTemplate || ''
  const safeClearBody =
    !clearBodyErr.value ? clearBodyTemplate.value.trim() : loadedRule.value?.clearEmailBodyTemplate || ''
  const payload = {
    registerMappingId: alarmMappingId.value,
    name: alarmName.value.trim(),
    condition: alarmCondition.value,
    threshold: Number(alarmThreshold.value),
    clearDeadband: deadband,
    holdSeconds: Math.round(Number(alarmHoldSec.value || '0')),
    pollIntervalSeconds: Math.round(Number(alarmPollSec.value || '10')),
    severity: alarmSeverity.value,
    notifyEmails: alarmEmails.value,
    notifyOnClear: alarmNotifyOnClear.value,
    emailSubjectTemplate: subjectTemplate.value.trim(),
    emailBodyTemplate: bodyTemplate.value.trim(),
    clearEmailSubjectTemplate: safeClearSubject,
    clearEmailBodyTemplate: safeClearBody,
    emailTimezone: timezone.value,
    emailIncludeDetails: includeDetails.value,
    isActive: alarmActive.value,
  }

  saving.value = true
  try {
    if (isCreateMode.value) {
      const created = await apiRequest<AlarmRule>(
        `/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`,
        {
          method: 'POST',
          body: JSON.stringify(payload),
        },
      )
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.created', { name: created.name }))
      await router.replace({
        path: `/sites/${siteId.value}/manage/webview/alarms/${created.id}`,
        query: mainTab.value === 'email' ? { tab: 'email' } : undefined,
      })
    } else if (loadedRule.value) {
      const updated = await apiRequest<AlarmRule>(
        `/api/v1/webview/sites/${siteId.value}/operator/alarm-rules/${loadedRule.value.id}`,
        {
          method: 'PATCH',
          body: JSON.stringify(payload),
        },
      )
      hydrateFromRule(updated)
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.updated', { name: updated.name }))
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.alarms.toasts.saveFailed'))
  } finally {
    saving.value = false
  }
}

watch(alarmNotifyOnClear, (enabled) => {
  if (!enabled && emailTab.value === 'CLEAR') {
    emailTab.value = 'TRIGGER'
  }
})

watch(
  () => [siteId.value, ruleId.value],
  () => {
    void loadData()
  },
)

watch(
  () => route.query.tab,
  (q) => {
    if (q === 'email' || q === 'trigger') {
      mainTab.value = q
    }
  },
)

onMounted(() => {
  void loadData()
})

onUnmounted(() => {
  if (cooldownTimer) clearInterval(cooldownTimer)
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top Header + Unified Tab Switcher -->
    <div class="space-y-3 border-b border-slate-800 pb-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0 space-y-1">
          <RouterLink
            :to="backRoute"
            class="inline-flex min-h-[36px] items-center gap-1.5 py-1 text-xs font-medium text-amber-300 transition hover:text-amber-200 sm:min-h-0 sm:py-0"
          >
            <ArrowLeft class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.backToAlarms') }}
          </RouterLink>
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{
              isCreateMode
                ? alarmName.trim() || t('siteAdmin.webviewManage.alarms.modal.addTitle')
                : alarmName.trim() || loadedRule?.name || t('siteAdmin.webviewManage.alarms.modal.editTitle')
            }}
          </h1>
        </div>

        <div v-if="!loading && !notFound" class="flex shrink-0 flex-wrap items-center gap-2">
          <button
            :type="mainTab === 'trigger' ? 'submit' : 'button'"
            :form="mainTab === 'trigger' ? 'alarm-rule-form' : undefined"
            :disabled="saving"
            class="inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9"
            @click="mainTab !== 'trigger' && saveRule()"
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

      <!-- Top Tab Switch: Trigger & Rule | Email Content -->
      <div v-if="!loading && !notFound" class="flex flex-wrap gap-1.5 pt-1" role="tablist">
        <button
          type="button"
          role="tab"
          :aria-selected="mainTab === 'trigger'"
          class="inline-flex min-h-[40px] items-center gap-2 rounded-lg px-3.5 py-2 text-xs font-medium transition sm:min-h-0 sm:py-1.5"
          :class="
            mainTab === 'trigger'
              ? 'border border-amber-500/35 bg-amber-500/20 text-amber-200'
              : 'border border-transparent text-slate-400 hover:bg-slate-800 hover:text-white'
          "
          @click="switchMainTab('trigger')"
        >
          <Bell class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.tabTrigger') }}
          <span
            v-if="submitted && hasTriggerErrors"
            class="h-1.5 w-1.5 rounded-full bg-rose-400"
            aria-hidden="true"
          />
        </button>

        <button
          type="button"
          role="tab"
          :aria-selected="mainTab === 'email'"
          class="inline-flex min-h-[40px] items-center gap-2 rounded-lg px-3.5 py-2 text-xs font-medium transition sm:min-h-0 sm:py-1.5"
          :class="
            mainTab === 'email'
              ? 'border border-sky-500/35 bg-sky-500/20 text-sky-200'
              : 'border border-transparent text-slate-400 hover:bg-slate-800 hover:text-white'
          "
          @click="switchMainTab('email')"
        >
          <Mail class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.tabEmail') }}
          <span
            v-if="firstEmailError"
            class="h-1.5 w-1.5 rounded-full bg-rose-400"
            aria-hidden="true"
          />
        </button>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div
      v-if="loading"
      aria-busy="true"
      :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.loading')"
      class="grid gap-5 xl:grid-cols-12"
    >
      <div class="h-80 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 xl:col-span-7" />
      <div class="h-72 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 xl:col-span-5" />
    </div>

    <!-- Not Found -->
    <div
      v-else-if="notFound"
      role="status"
      class="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center"
    >
      <p class="text-sm font-medium text-slate-200">
        {{ t('siteAdmin.webviewManage.alarms.emailTemplate.notFound') }}
      </p>
      <button
        type="button"
        class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs text-slate-200 hover:bg-slate-700 sm:h-9"
        @click="router.push(backRoute)"
      >
        <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('siteAdmin.webviewManage.alarms.emailTemplate.backToAlarms') }}
      </button>
    </div>

    <!-- TAB 1: Alarm Trigger & Rule Configuration -->
    <AlarmTriggerTab
      v-else-if="mainTab === 'trigger'"
      v-model:name="alarmName"
      v-model:mapping-id="alarmMappingId"
      v-model:condition="alarmCondition"
      v-model:threshold="alarmThreshold"
      v-model:deadband="alarmDeadband"
      v-model:hold-sec="alarmHoldSec"
      v-model:poll-sec="alarmPollSec"
      v-model:severity="alarmSeverity"
      v-model:emails="alarmEmails"
      v-model:email-draft="alarmEmailDraft"
      v-model:notify-on-clear="alarmNotifyOnClear"
      v-model:active="alarmActive"
      :is-create-mode="isCreateMode"
      :saving="saving"
      :devices="devices"
      :mappings="mappings"
      :members="members"
      :bound-mapping="boundMapping"
      :bound-unit="boundUnit"
      :needs-deadband="needsDeadband"
      :submitted="submitted"
      :touched="touched"
      :trigger-errors="triggerErrors"
      :email-err="alarmEmailErr"
      @submit="saveRule"
      @add-emails="addAlarmEmailsFromDraft"
      @touch="(f) => (touched[f] = true)"
    />

    <!-- TAB 2: Email Content, Variables, Live Preview & Test Send -->
    <AlarmEmailTab
      v-else
      v-model:email-tab="emailTab"
      v-model:subject-template="subjectTemplate"
      v-model:body-template="bodyTemplate"
      v-model:clear-subject-template="clearSubjectTemplate"
      v-model:clear-body-template="clearBodyTemplate"
      v-model:timezone="timezone"
      v-model:include-details="includeDetails"
      :site-id="siteId"
      :site-name="siteName"
      :is-create-mode="isCreateMode"
      :saving="saving"
      :register-mapping-id="alarmMappingId"
      :rule-name="alarmName"
      :condition="alarmCondition"
      :threshold="alarmThreshold"
      :hold-seconds="alarmHoldSec"
      :severity="alarmSeverity"
      :notify-on-clear="alarmNotifyOnClear"
      :bound-device-name="boundDeviceName"
      :bound-register-name="boundRegisterName"
      :bound-unit="boundUnit"
      :subject-error="subjectError"
      :body-error="bodyError"
      :has-email-error="Boolean(firstEmailError)"
      :cooldown-sec="cooldownSec"
      :on-start-cooldown="startCooldown"
      @save="saveRule"
    />
  </div>
</template>
