<script lang="ts">
import { reactive } from 'vue'

// Survives tab unmount/remount so an in-flight activation PATCH cannot be double-submitted.
const togglingLifecyclePortals = reactive(new Set<string>())
</script>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Power, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail } from '../../types/iam'
import ConfirmActionModal from '../ConfirmActionModal.vue'
import DeleteConfirmModal from '../DeleteConfirmModal.vue'

const props = defineProps<{
  portal: PortalDetail
  parentSiteId: string
  apiScope: 'operator' | 'admin'
  itemTitle?: string
  onUpdated?: (portal: PortalDetail) => void
  onDeleted?: () => void | Promise<void>
}>()

const { t } = useI18n()
const siteStore = useSiteStore()
const toast = useToastStore()

const togglingActive = computed(() => togglingLifecyclePortals.has(props.portal.id))
const showToggleConfirm = ref(false)
const showDeleteModal = ref(false)

const apiUrl = computed(() =>
  props.apiScope === 'admin'
    ? `/api/v1/iam/admin/sites/${props.parentSiteId}/portals/${props.portal.id}`
    : `/api/v1/iam/sites/${props.parentSiteId}/operator/portals/${props.portal.id}`,
)

const activating = computed(() => !props.portal.isActive)

async function confirmToggleActive() {
  const cur = props.portal
  if (togglingLifecyclePortals.has(cur.id)) return
  togglingLifecyclePortals.add(cur.id)
  try {
    const updated = await apiRequest<PortalDetail>(apiUrl.value, {
      method: 'PATCH',
      body: JSON.stringify({ isActive: !cur.isActive }),
    })
    showToggleConfirm.value = false
    props.onUpdated?.(updated)
    toast.success(
      cur.isActive
        ? t('siteAdmin.settings.subSite.toasts.deactivated', { name: cur.name })
        : t('siteAdmin.settings.subSite.toasts.activated', { name: cur.name }),
    )
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('siteAdmin.settings.subSite.toasts.stateUpdateFailed'))
  } finally {
    togglingLifecyclePortals.delete(cur.id)
  }
}

async function confirmDelete() {
  const cur = props.portal
  showDeleteModal.value = false
  try {
    const res = await apiRequest<{ warnings?: string[] }>(apiUrl.value, { method: 'DELETE' })
    toast.success(t('siteAdmin.settings.subSite.toasts.deleted', { name: cur.name }))
    if (res?.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    // Navigate away before refreshing siteStore, because removing the deleted portal unmounts this view.
    await props.onDeleted?.()
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('siteAdmin.settings.subSite.toasts.deleteFailed'))
  }
}
</script>

<template>
  <div class="space-y-5">
    <!-- Activation / Deactivation -->
    <section class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-white">
          {{ portal.isActive ? t('siteAdmin.settings.subSite.lifecycle.deactivateTitle') : t('siteAdmin.settings.subSite.lifecycle.activateTitle') }}
        </h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{
            portal.isActive
              ? t('siteAdmin.settings.subSite.lifecycle.deactivateCardDesc')
              : t('siteAdmin.settings.subSite.lifecycle.activateCardDesc')
          }}
        </p>
      </div>
      <button
        type="button"
        :disabled="togglingActive"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
        :class="
          portal.isActive
            ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
            : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
        "
        @click="showToggleConfirm = true"
      >
        <Power class="h-3.5 w-3.5" aria-hidden="true" />
        {{ portal.isActive ? t('siteAdmin.settings.subSite.lifecycle.deactivateTitle') : t('siteAdmin.settings.subSite.lifecycle.activateTitle') }}
      </button>
    </section>

    <!-- Danger Zone: Delete Sub-Site -->
    <section class="flex flex-col gap-3 rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-rose-200">{{ t('siteAdmin.settings.subSite.lifecycle.deleteTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.settings.subSite.lifecycle.deleteCardDesc') }}
        </p>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:h-9 sm:self-auto"
        @click="showDeleteModal = true"
      >
        <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('siteAdmin.settings.subSite.lifecycle.deleteTitle') }}
      </button>
    </section>

    <ConfirmActionModal
      :open="showToggleConfirm"
      :title="
        activating
          ? t('siteAdmin.settings.subSite.lifecycle.activateTitle')
          : t('siteAdmin.settings.subSite.lifecycle.deactivateTitle')
      "
      :item-name="itemTitle || portal.name"
      :description="
        activating
          ? t(
              apiScope === 'admin'
                ? 'platformAdmin.subSiteDetail.settings.activateConfirmDesc'
                : 'siteAdmin.settings.subSite.lifecycle.activateConfirmDesc',
            )
          : t(
              apiScope === 'admin'
                ? 'platformAdmin.subSiteDetail.settings.deactivateConfirmDesc'
                : 'siteAdmin.settings.subSite.lifecycle.deactivateConfirmDesc',
            )
      "
      :confirm-label="
        activating
          ? t('siteAdmin.settings.subSite.lifecycle.activateTitle')
          : t('siteAdmin.settings.subSite.lifecycle.deactivateTitle')
      "
      :tone="activating ? 'success' : 'warning'"
      :busy="togglingActive"
      @close="showToggleConfirm = false"
      @confirm="confirmToggleActive"
    />

    <DeleteConfirmModal
      :open="showDeleteModal"
      :title="t('siteAdmin.settings.subSite.lifecycle.deleteTitle')"
      :item-name="portal.name"
      :description="
        apiScope === 'admin'
          ? t('platformAdmin.subSiteDetail.settings.deleteModalDesc')
          : t('siteAdmin.settings.subSite.lifecycle.deleteModalDesc')
      "
      :confirm-label="t('siteAdmin.settings.subSite.lifecycle.deleteTitle')"
      :require-confirm-text="portal.slug"
      :confirm-input-label="t('siteAdmin.settings.subSite.lifecycle.deleteConfirmInputLabel')"
      @close="showDeleteModal = false"
      @confirm="confirmDelete"
    />
  </div>
</template>
