import { nextTick, onMounted, onUnmounted, watch, type Ref } from 'vue'

const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

export interface UseFocusTrapOptions {
  /** Element to focus when the trap activates (falls back to first focusable inside container). */
  initialFocusRef?: Ref<HTMLElement | null>
  /** Element to restore focus to when closed (falls back to document.activeElement at open time). */
  returnFocusRef?: Ref<HTMLElement | null>
  /** Called when Escape is pressed while active. */
  onEscape?: () => void
}

/**
 * Manages Escape-to-close, Tab focus cycling inside a modal/drawer container,
 * and restoring focus to the triggering element on close.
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
      await nextTick()
      panel = containerRef.value
      if (options.initialFocusRef?.value) {
        options.initialFocusRef.value.focus()
        return
      }
      const first = containerRef.value?.querySelector<HTMLElement>(FOCUSABLE_SELECTOR)
      first?.focus()
    } else {
      await nextTick()
      // Another dialog opened in the same step (sheet action -> modal): leave its focus alone.
      const focusedDialog = document.activeElement?.closest('[aria-modal="true"]')
      if (focusedDialog && focusedDialog !== panel) {
        previouslyFocused = null
        return
      }
      if (options.returnFocusRef?.value) {
        options.returnFocusRef.value.focus()
      } else if (previouslyFocused) {
        previouslyFocused.focus()
      }
      previouslyFocused = null
    }
  })

  function onKeydown(e: KeyboardEvent) {
    if (!active.value) return
    if (e.key === 'Escape' && options.onEscape) {
      options.onEscape()
      return
    }
    if (e.key !== 'Tab' || !containerRef.value) return
    const focusables = Array.from(
      containerRef.value.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR),
    ).filter((el) => el.offsetParent !== null)
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }

  onMounted(() => document.addEventListener('keydown', onKeydown))
  onUnmounted(() => document.removeEventListener('keydown', onKeydown))
}
