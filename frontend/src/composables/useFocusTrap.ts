import { nextTick, onUnmounted, watch, type Ref } from 'vue'

const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

type KeyHandler = (e: KeyboardEvent) => void

// Open dialogs, topmost last. Only the top one gets the keys, and nothing listens while none is open.
const openTraps: KeyHandler[] = []

function onDocumentKeydown(e: KeyboardEvent) {
  openTraps.at(-1)?.(e)
}

function addTrap(handler: KeyHandler) {
  if (openTraps.length === 0) document.addEventListener('keydown', onDocumentKeydown)
  openTraps.push(handler)
}

function removeTrap(handler: KeyHandler) {
  const index = openTraps.indexOf(handler)
  if (index === -1) return
  openTraps.splice(index, 1)
  if (openTraps.length === 0) document.removeEventListener('keydown', onDocumentKeydown)
}

export interface UseFocusTrapOptions {
  /** Element to focus when the trap activates (falls back to first focusable inside container). */
  initialFocusRef?: Ref<HTMLElement | null>
  /** Called when Escape is pressed while this is the topmost open dialog. */
  onEscape?: () => void
}

/**
 * Manages Escape-to-close, Tab focus cycling inside a modal/drawer container,
 * and restoring focus to the triggering element on close.
 *
 * Dropdowns inside a dialog close themselves on Escape (capture phase + stopPropagation). A popup that is
 * teleported out of the dialog and holds focusable content needs `data-popup`, so Tab cycles inside it.
 */
export function useFocusTrap(
  active: Ref<boolean>,
  containerRef: Ref<HTMLElement | null>,
  options: UseFocusTrapOptions = {},
) {
  let previouslyFocused: HTMLElement | null = null
  let panel: HTMLElement | null = null

  watch(active, async (isOpen) => {
    if (isOpen) {
      previouslyFocused = document.activeElement as HTMLElement | null
      addTrap(onKeydown)
      await nextTick()
      panel = containerRef.value
      const target = options.initialFocusRef?.value ?? panel?.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)
      target?.focus()
    } else {
      removeTrap(onKeydown)
      await nextTick()
      // Focus was already moved on purpose, e.g. a sheet action opened another dialog: leave it alone.
      const focused = document.activeElement
      if (!focused || focused === document.body || panel?.contains(focused)) previouslyFocused?.focus()
      previouslyFocused = null
    }
  })

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      options.onEscape?.()
      return
    }
    const focused = document.activeElement
    const zone = focused?.closest<HTMLElement>('[data-popup]') ?? containerRef.value
    if (e.key !== 'Tab' || !zone) return
    const focusables = Array.from(zone.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
      (el) => el.offsetParent !== null,
    )
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    // Outside covers focus dropped to <body>, e.g. when the focused button got disabled.
    const outside = !zone.contains(focused)
    if (e.shiftKey ? outside || focused === first : outside || focused === last) {
      e.preventDefault()
      ;(e.shiftKey ? last : first)?.focus()
    }
  }

  onUnmounted(() => removeTrap(onKeydown))
}
