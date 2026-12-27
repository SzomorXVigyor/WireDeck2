<script lang="ts">
// Device rows of one site mount together, so they share a single request.
const pendingVpnDetails = new Map<string, Promise<SiteVpnDetails>>()

function fetchVpnDetails(siteId: string): Promise<SiteVpnDetails> {
  let req = pendingVpnDetails.get(siteId)
  if (!req) {
    req = apiRequest<SiteVpnDetails>(`/api/v1/iam/sites/${siteId}/operator/vpn/peers`).finally(() =>
      pendingVpnDetails.delete(siteId),
    )
    pendingVpnDetails.set(siteId, req)
  }
  return req
}
</script>

<script setup lang="ts">
// IP address field for a device inside a site. Typing an address by hand always
// works. On managed-VPN sites the field also lists the site's VPN endpoints, and
// whatever has been typed narrows that list.
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, ChevronDown } from 'lucide-vue-next'
import { apiRequest } from '../services/api'
import { useSiteStore } from '../stores/sites'
import type { SiteVpnDetails, VpnPeer } from '../types/iam'

const props = withDefaults(
  defineProps<{
    id?: string
    modelValue: string
    siteId: string
    placeholder?: string
    invalid?: boolean
    inputClass?: string
  }>(),
  { id: undefined, placeholder: '', invalid: false, inputClass: 'h-10 rounded-lg px-3 sm:h-9' },
)

const emit = defineEmits<{
  'update:modelValue': [value: string]
  blur: []
}>()

const siteStore = useSiteStore()
const { t } = useI18n()
const listId = useId()
const inputRef = ref<HTMLInputElement | null>(null)
const menuRef = ref<HTMLElement | null>(null)
const peers = ref<VpnPeer[]>([])
const open = ref(false)
// Stays false until the user types, so focusing an already filled field still
// lists every endpoint instead of only the one it holds.
const filtering = ref(false)
const activeIndex = ref(-1)
const menuStyle = ref<Record<string, string>>({})

const ipOf = (p: VpnPeer) => p.assignedIp.split('/')[0]
const typeLabel = (p: VpnPeer) => {
  if (p.peerType === 'USER' || p.peerType === 'MANAGEMENT' || p.peerType === 'SITE') {
    return t(`siteAdmin.vpn.peerTypes.${p.peerType}`)
  }
  return p.peerType.charAt(0) + p.peerType.slice(1).toLowerCase()
}

const current = computed(() => props.modelValue.trim().toLowerCase())
const matches = computed(() => {
  if (!filtering.value || !current.value) return peers.value
  return peers.value.filter((p) => ipOf(p).toLowerCase().includes(current.value))
})
const showMenu = computed(() => open.value && matches.value.length > 0)

// The menu is teleported and fixed, like CustomSelect, because the forms live
// in scrolling modals that would clip an absolutely positioned list.
async function place() {
  if (!showMenu.value) return
  await nextTick()
  const input = inputRef.value
  const menu = menuRef.value
  if (!input || !menu) return
  const rect = input.getBoundingClientRect()
  const height = Math.min(menu.scrollHeight, 240)
  const below = window.innerHeight - rect.bottom
  const top = below < height + 14 && rect.top > below ? rect.top - height - 4 : rect.bottom + 4
  menuStyle.value = {
    top: `${Math.round(top)}px`,
    left: `${Math.round(rect.left)}px`,
    width: `${Math.round(rect.width)}px`,
  }
}

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  // Strip trailing CIDR prefix (e.g. "10.100.1.5/32" pasted from VPN tables) before removing
  // non-IP characters so the prefix length is not concatenated onto the last octet.
  const withoutCidr = el.value.trim().replace(/\/\d*$/, '')
  const cleaned = withoutCidr.replace(/[^0-9a-fA-F:.]/g, '')
  if (cleaned !== el.value) el.value = cleaned
  emit('update:modelValue', cleaned)
  filtering.value = true
  open.value = true
  activeIndex.value = -1
}

function onFocus() {
  filtering.value = false
  open.value = true
  activeIndex.value = -1
}

function onBlur() {
  open.value = false
  emit('blur')
}

function select(p: VpnPeer) {
  emit('update:modelValue', ipOf(p))
  filtering.value = false
  open.value = false
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    const n = matches.value.length
    if (n === 0) return
    e.preventDefault()
    open.value = true
    const dir = e.key === 'ArrowDown' ? 1 : -1
    activeIndex.value = activeIndex.value < 0 ? (dir > 0 ? 0 : n - 1) : (activeIndex.value + dir + n) % n
  } else if (e.key === 'Enter' && showMenu.value && matches.value[activeIndex.value]) {
    // Pick the highlighted endpoint instead of submitting the form.
    e.preventDefault()
    select(matches.value[activeIndex.value])
  } else if (e.key === 'Escape' && showMenu.value) {
    // Close the list only; the modal's own Escape handling must not fire.
    e.preventDefault()
    e.stopPropagation()
    open.value = false
  }
}

watch([showMenu, matches], () => void place())
watch(activeIndex, async (idx) => {
  await nextTick()
  if (idx >= 0) document.getElementById(`${listId}-${idx}`)?.scrollIntoView({ block: 'nearest' })
})

// Reload reachable VPN endpoints whenever siteId changes or siteStore finishes loading.
// Only enabled MANAGEMENT (.1.x) and SITE (.2.x+) peers are offered; USER peers (.0.x)
// are excluded by TargetDeviceSubnets() and would always be rejected with 422.
watch(
  () => [props.siteId, siteStore.byId(props.siteId)?.vpnMode] as const,
  async ([id, mode], _, onCleanup) => {
    let cancelled = false
    onCleanup(() => {
      cancelled = true
    })
    if (!id || mode !== 'MANAGED') {
      peers.value = []
      return
    }
    try {
      const details = await fetchVpnDetails(id)
      if (cancelled) return
      peers.value = (details.peers ?? []).filter(
        (p) => (p.peerType === 'MANAGEMENT' || p.peerType === 'SITE') && p.isEnabled,
      )
    } catch {
      if (!cancelled) peers.value = []
    }
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('resize', place)
  window.addEventListener('scroll', place, true)
})

onUnmounted(() => {
  window.removeEventListener('resize', place)
  window.removeEventListener('scroll', place, true)
})
</script>

<template>
  <div class="relative">
    <input
      :id="id"
      ref="inputRef"
      :value="modelValue"
      :placeholder="placeholder"
      role="combobox"
      aria-autocomplete="list"
      :aria-expanded="showMenu"
      :aria-controls="listId"
      :aria-activedescendant="showMenu && activeIndex >= 0 ? `${listId}-${activeIndex}` : undefined"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      class="w-full border bg-slate-950 font-mono text-xs text-white transition focus:outline-none"
      :class="[
        inputClass,
        invalid ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500',
        peers.length > 0 ? 'pr-8' : '',
      ]"
      @input="onInput"
      @focus="onFocus"
      @click="open = true"
      @blur="onBlur"
      @keydown="onKeydown"
    />
    <ChevronDown
      v-if="peers.length > 0"
      class="pointer-events-none absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400 transition-transform duration-150"
      :class="showMenu ? 'rotate-180 text-amber-300' : ''"
      aria-hidden="true"
    />

    <Teleport to="body">
      <div
        v-if="showMenu"
        ref="menuRef"
        :style="menuStyle"
        class="fixed z-[75] max-h-[240px] overflow-y-auto rounded-xl border border-slate-700 bg-slate-900 py-1 shadow-2xl"
      >
        <p class="px-3 pb-1 pt-1.5 text-[10px] font-medium uppercase tracking-wide text-slate-500">
          {{ t('siteAdmin.vpn.title') }}
        </p>
        <div :id="listId" role="listbox" :aria-label="t('siteAdmin.vpn.title')">
          <!-- mousedown.prevent keeps focus in the input, so picking an option does not blur and close the list first -->
          <button
            v-for="(p, idx) in matches"
            :id="`${listId}-${idx}`"
            :key="p.id"
            type="button"
            role="option"
            tabindex="-1"
            :aria-selected="ipOf(p).toLowerCase() === current"
            class="flex min-h-10 w-full items-center justify-between gap-3 px-3 py-2 text-left text-xs transition sm:min-h-0"
            :class="
              ipOf(p).toLowerCase() === current
                ? 'bg-amber-500/15 font-medium text-amber-200'
                : idx === activeIndex
                  ? 'bg-slate-800 text-white'
                  : 'text-slate-200'
            "
            @mousedown.prevent
            @mouseenter="activeIndex = idx"
            @click="select(p)"
          >
            <span class="min-w-0">
              <span class="block truncate">{{ p.name }}</span>
              <span class="block truncate text-[10px] font-normal text-slate-400">{{ typeLabel(p) }}</span>
            </span>
            <span class="flex shrink-0 items-center gap-2 font-mono tabular-nums">
              {{ ipOf(p) }}
              <Check v-if="ipOf(p).toLowerCase() === current" class="h-3.5 w-3.5 text-amber-300" aria-hidden="true" />
            </span>
          </button>
        </div>
      </div>
    </Teleport>
  </div>
</template>
