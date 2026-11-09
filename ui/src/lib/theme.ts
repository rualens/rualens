import { useSyncExternalStore } from 'react'

/** The user's theme choice; 'system' follows the OS color scheme. */
export type ThemePref = 'system' | 'light' | 'dark'

// Keep in sync with the inline script in index.html, which applies the
// theme before first paint.
const storageKey = 'rualens.theme'
const darkQuery = matchMedia('(prefers-color-scheme: dark)')
const listeners = new Set<() => void>()

export function getThemePref(): ThemePref {
  try {
    const v = localStorage.getItem(storageKey)
    if (v === 'light' || v === 'dark') return v
  } catch {
    // Storage can be unavailable (private mode, blocked site data).
  }
  return 'system'
}

/** applyTheme resolves the preference and sets data-theme on <html>, which the CSS tokens key on. */
function applyTheme(pref: ThemePref) {
  document.documentElement.dataset.theme = pref === 'system' ? (darkQuery.matches ? 'dark' : 'light') : pref
}

export function setThemePref(pref: ThemePref) {
  try {
    if (pref === 'system') localStorage.removeItem(storageKey)
    else localStorage.setItem(storageKey, pref)
  } catch {
    // The choice still applies to this page view.
  }
  applyTheme(pref)
  listeners.forEach((l) => l())
}

/** initTheme applies the stored preference and follows OS changes while it is 'system'. */
export function initTheme() {
  applyTheme(getThemePref())
  darkQuery.addEventListener('change', () => applyTheme(getThemePref()))
}

export function useThemePref(): ThemePref {
  return useSyncExternalStore((l) => {
    listeners.add(l)
    return () => listeners.delete(l)
  }, getThemePref)
}
