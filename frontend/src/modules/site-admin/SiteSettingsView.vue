<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Mail, MailPlus, Trash2 } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { SiteMember } from '../../types/iam'
import { validateEmail } from '../../utils/validation'
import StatusBadge from '../../components/StatusBadge.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const route = useRoute()
const toast = useToastStore()
const { t } = useI18n()
const siteId = computed(() => String(route.params.siteId || ''))

const members = ref<SiteMember[]>([])
const memberPag = usePagination(members)
const inviteEmail = ref('')
const emailTouched = ref(false)
const submitting = ref(false)
const memberToRemove = ref<SiteMember | null>(null)

const emailError = computed(() =>
  emailTouched.value ? validateEmail(inviteEmail.value, t('siteAdmin.members.emailLabel')) : null,
)

async function loadMembers() {
  try {
    const res = await apiRequest<{ members: SiteMember[] }>(
      `/api/v1/iam/sites/${siteId.value}/operator/members`,
    )
    members.value = res.members || []
  } catch (err) {
    toast.error(err, t('siteAdmin.members.toasts.loadFailed'))
  }
}

onMounted(loadMembers)
watch(siteId, loadMembers)

async function inviteMember() {
  emailTouched.value = true
  const vErr = validateEmail(inviteEmail.value, t('siteAdmin.members.emailLabel'))
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  submitting.value = true
  try {
    const res = await apiRequest<{ member: SiteMember; createdNew: boolean; inviteSent: boolean }>(
      `/api/v1/iam/sites/${siteId.value}/operator/members/invite`,
      {
        method: 'POST',
        body: JSON.stringify({ email: inviteEmail.value.trim() }),
      },
    )
    if (res.createdNew) {
      if (res.inviteSent) {
        toast.success(t('siteAdmin.members.toasts.invitedSuccess', { email: res.member.email }))
      } else {
        toast.warning(t('siteAdmin.members.toasts.invitedMailFailed', { email: res.member.email }))
      }
    } else {
      toast.success(
        t('siteAdmin.members.toasts.addedExisting', { email: res.member.email, role: res.member.role }),
      )
    }
    inviteEmail.value = ''
    emailTouched.value = false
    await loadMembers()
  } catch (err) {
    toast.error(err, t('siteAdmin.members.toasts.addFailed'))
  } finally {
    submitting.value = false
  }
}

const resendingId = ref<string | null>(null)

async function resendInvite(m: SiteMember) {
  resendingId.value = m.userId
  try {
    const res = await apiRequest<{ inviteSent: boolean }>(
      `/api/v1/iam/sites/${siteId.value}/operator/members/${m.userId}/resend-invite`,
      { method: 'POST' },
    )
    if (res.inviteSent) {
      toast.success(t('siteAdmin.members.toasts.resendSuccess', { email: m.email }))
    } else {
      toast.warning(t('siteAdmin.members.toasts.resendMailFailed', { email: m.email }))
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.members.toasts.resendFailed'))
    if (err instanceof ApiError && err.status === 409) {
      await loadMembers()
    }
  } finally {
    resendingId.value = null
  }
}

function removeMember(m: SiteMember) {
  memberToRemove.value = m
}

async function confirmRemoveMember() {
  const m = memberToRemove.value
  memberToRemove.value = null
  if (!m) return
  try {
    await apiRequest(`/api/v1/iam/sites/${siteId.value}/operator/members/${m.userId}`, {
      method: 'DELETE',
    })
    toast.success(t('siteAdmin.members.toasts.removeSuccess', { email: m.email }))
    await loadMembers()
  } catch (err) {
    toast.error(err, t('siteAdmin.members.toasts.removeFailed'))
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.members.title') }}</h1>
      <i18n-t keypath="siteAdmin.members.subtitle" tag="p" class="mt-0.5 text-xs text-slate-400">
        <template #role>
          <code class="font-mono text-slate-200">SITE_MEMBER</code>
        </template>
      </i18n-t>
    </div>

    <!-- Invite or Add Member as SITE_MEMBER -->
    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.members.addOrInviteTitle') }}</h2>
      <p class="mt-1 text-xs text-slate-400">
        {{ t('siteAdmin.members.addOrInviteDesc') }}
      </p>
      <form novalidate class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-start" @submit.prevent="inviteMember">
        <div class="w-full min-w-0 sm:flex-1">
          <input
            v-model="inviteEmail"
            type="email"
            placeholder="member@company.com"
            class="h-10 w-full min-w-0 rounded-lg border bg-slate-950 px-3 text-sm text-white focus:outline-none"
            :class="emailError ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
            @blur="emailTouched = true"
          />
          <p v-if="emailError" class="mt-1 text-[11px] text-rose-400">{{ emailError }}</p>
        </div>
        <button
          type="submit"
          :disabled="submitting"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
        >
          <MailPlus class="h-4 w-4" />
          {{ submitting ? t('siteAdmin.members.adding') : t('siteAdmin.members.addInviteButton') }}
        </button>
      </form>
    </section>

    <!-- Current Site Members -->
    <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.members.listTitle') }}</h2>
        <i18n-t keypath="siteAdmin.members.listDesc" tag="p" class="mt-0.5 text-xs text-slate-400">
          <template #role>
            <code class="font-mono text-slate-300">SITE_MEMBER</code>
          </template>
        </i18n-t>
      </div>

      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="m in memberPag.paginatedItems.value" :key="m.userId" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <p class="break-all font-mono text-sm text-slate-100">{{ m.email }}</p>
            <StatusBadge :status="m.status" size="sm" />
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span
              class="rounded px-2 py-0.5 font-mono text-[11px]"
              :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
            >
              {{ m.role }}
            </span>
            <div v-if="m.role === 'SITE_MEMBER'" class="flex flex-wrap items-center gap-2">
              <button
                v-if="m.status === 'INVITED'"
                type="button"
                :disabled="resendingId === m.userId"
                class="inline-flex h-8 items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 text-[11px] font-medium text-amber-200 hover:bg-amber-500/20 disabled:opacity-50"
                @click="resendInvite(m)"
              >
                <Mail class="h-3 w-3" /> {{ t('siteAdmin.members.resendInvite') }}
              </button>
              <button
                type="button"
                class="inline-flex h-8 items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] font-medium text-rose-300 hover:bg-rose-500/20"
                @click="removeMember(m)"
              >
                <Trash2 class="h-3 w-3" /> {{ t('siteAdmin.members.remove') }}
              </button>
            </div>
          </div>
        </div>
        <div v-if="members.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
          {{ t('siteAdmin.members.empty') }}
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-5 py-2.5">{{ t('siteAdmin.members.table.email') }}</th>
              <th class="px-4 py-2.5">{{ t('siteAdmin.members.table.siteRole') }}</th>
              <th class="px-4 py-2.5">{{ t('siteAdmin.members.table.accountStatus') }}</th>
              <th class="px-5 py-2.5 text-right">{{ t('siteAdmin.members.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="m in memberPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
              <td class="px-5 py-2.5 font-mono text-slate-200">{{ m.email }}</td>
              <td class="px-4 py-2.5">
                <span
                  class="rounded px-1.5 py-0.5 font-mono text-[11px]"
                  :class="m.role === 'SITE_OPERATOR' ? 'bg-amber-500/15 text-amber-300' : 'bg-slate-800 text-slate-300'"
                >
                  {{ m.role }}
                </span>
              </td>
              <td class="px-4 py-2.5"><StatusBadge :status="m.status" size="sm" /></td>
              <td class="px-5 py-2.5 text-right">
                <div v-if="m.role === 'SITE_MEMBER'" class="inline-flex items-center justify-end gap-1.5">
                  <button
                    v-if="m.status === 'INVITED'"
                    type="button"
                    :disabled="resendingId === m.userId"
                    class="inline-flex items-center gap-1 rounded border border-amber-500/40 bg-amber-500/10 px-2 py-1 text-[11px] text-amber-200 transition hover:bg-amber-500/20 disabled:opacity-50"
                    @click="resendInvite(m)"
                  >
                    <Mail class="h-3 w-3" /> {{ t('siteAdmin.members.resendInvite') }}
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-rose-500/30 bg-rose-500/10 px-2 py-1 text-[11px] text-rose-300 transition hover:bg-rose-500/20"
                    @click="removeMember(m)"
                  >
                    <Trash2 class="h-3 w-3" /> {{ t('siteAdmin.members.remove') }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="members.length === 0">
              <td colspan="4" class="px-5 py-6 text-center text-slate-500">{{ t('siteAdmin.members.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="memberPag.page.value"
        v-model:page-size="memberPag.pageSize.value"
        :total-items="memberPag.totalItems.value"
      />
    </section>

    <DeleteConfirmModal
      :open="Boolean(memberToRemove)"
      :title="
        memberToRemove?.status === 'INVITED'
          ? t('siteAdmin.members.removeModal.revokeTitle')
          : t('siteAdmin.members.removeModal.removeTitle')
      "
      :item-name="memberToRemove?.email || ''"
      :description="
        memberToRemove?.status === 'INVITED'
          ? t('siteAdmin.members.removeModal.revokeDesc')
          : t('siteAdmin.members.removeModal.removeDesc')
      "
      @close="memberToRemove = null"
      @confirm="confirmRemoveMember"
    />
  </div>
</template>
