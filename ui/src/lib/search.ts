const event = 'rualens:search'

/** openSearch opens the search palette from any trigger (sidebar, phone top bar). */
export const openSearch = () => window.dispatchEvent(new Event(event))

export function onOpenSearch(cb: () => void) {
  window.addEventListener(event, cb)
  return () => window.removeEventListener(event, cb)
}
