import { onUnmounted, ref, watch, type Component } from 'vue'
import { useRoute } from 'vue-router'

/** One navigation entry, shared by the desktop sidebar, the phone tab bar and the More sheet. */
export interface ShellNavItem {
  to: string
  label: string
  /** Fits the phone tab bar; falls back to label. */
  shortLabel?: string
  icon: Component
  /** Starts a new divided group; a non-empty string is its heading. */
  section?: string
  badge?: number
  badgeClass?: string
}

const STORAGE_KEY = 'wd2_sidebar_collapsed'

// Shared across layouts so collapsing the desktop rail persists across surfaces
const desktopCollapsed = ref<boolean>(readInitialCollapsed())

function readInitialCollapsed(): boolean {
  try {
    return localStorage.getItem(STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

export function useShellNav() {
  const route = useRoute()
  const menuOpen = ref(false)

  function isActive(to: string): boolean {
    return route.path === to || (to !== '/' && route.path.startsWith(`${to}/`))
  }

  function toggleDesktopCollapsed() {
    desktopCollapsed.value = !desktopCollapsed.value
    try {
      localStorage.setItem(STORAGE_KEY, desktopCollapsed.value ? '1' : '0')
    } catch {
      // ignore storage errors
    }
  }

  function openMenu() {
    menuOpen.value = true
  }

  function closeMenu() {
    menuOpen.value = false
  }

  // Close menu sheet automatically whenever navigation occurs
  watch(
    () => route.fullPath,
    () => {
      menuOpen.value = false
    },
  )

  // Prevent background page scroll while menu sheet is open
  watch(menuOpen, (open) => {
    if (typeof document !== 'undefined') {
      document.body.style.overflow = open ? 'hidden' : ''
    }
  })

  onUnmounted(() => {
    if (typeof document !== 'undefined') {
      document.body.style.overflow = ''
    }
  })

  return {
    desktopCollapsed,
    menuOpen,
    isActive,
    toggleDesktopCollapsed,
    openMenu,
    closeMenu,
  }
}
