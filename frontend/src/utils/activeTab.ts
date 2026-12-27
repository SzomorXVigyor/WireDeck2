import type { ObjectDirective } from 'vue'

const seen = new WeakMap<HTMLElement, Element>()

function reveal(strip: HTMLElement) {
  const tab = strip.querySelector('[aria-selected="true"], [aria-current="page"]')
  if (!tab || seen.get(strip) === tab) return
  seen.set(strip, tab)
  const s = strip.getBoundingClientRect()
  const r = tab.getBoundingClientRect()
  strip.scrollLeft += r.left - s.left - (s.width - r.width) / 2
}

/** v-active-tab on a .wd-tabs strip: scrolls the selected tab into view when the strip is wider than the screen. */
export const vActiveTab: ObjectDirective<HTMLElement> = { mounted: reveal, updated: reveal }
