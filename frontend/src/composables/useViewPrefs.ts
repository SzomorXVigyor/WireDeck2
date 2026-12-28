import { ref } from 'vue'

export type ViewLayout = 'list' | 'cards'

const LAYOUT_KEY = 'wd2_view_layout'
const HIDE_SUB_SITES_KEY = 'wd2_hide_sub_sites'

function read(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function write(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // ignore storage errors
  }
}

// Per-device view preferences, shared by the pages that use them and Preferences
const viewLayout = ref<ViewLayout>(read(LAYOUT_KEY) === 'list' ? 'list' : 'cards')
const hideSubSites = ref(read(HIDE_SUB_SITES_KEY) === '1')

function setViewLayout(next: ViewLayout) {
  viewLayout.value = next
  write(LAYOUT_KEY, next)
}

function setHideSubSites(next: boolean) {
  hideSubSites.value = next
  write(HIDE_SUB_SITES_KEY, next ? '1' : '0')
}

export function useViewPrefs() {
  return { viewLayout, setViewLayout, hideSubSites, setHideSubSites }
}
