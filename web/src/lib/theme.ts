// The look of the window: light, dark, or as the device has it (public/theme.js sets it before the first
// paint). One choice for the whole window, wherever it is made.
import { useSyncExternalStore } from 'react'

export type ThemePreference = 'dark' | 'light' | 'system'
const KEY = 'servera.theme'
const listeners = new Set<() => void>()

function read(): ThemePreference {
  try {
    const v = localStorage.getItem(KEY)
    if (v === 'light' || v === 'dark') return v
  } catch {
    // storage unavailable
  }
  return 'system'
}

let preference: ThemePreference = read()

function apply() {
  const device = matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  document.documentElement.dataset.theme = preference === 'system' ? device : preference
}

function changed(next: ThemePreference) {
  preference = next
  apply()
  listeners.forEach((l) => l())
}

export function setTheme(next: ThemePreference) {
  try {
    localStorage.setItem(KEY, next)
  } catch {
    // private mode: the choice lasts for this page only
  }
  changed(next)
}

function subscribe(l: () => void) {
  if (listeners.size === 0) {
    matchMedia('(prefers-color-scheme: light)').addEventListener('change', apply)
    window.addEventListener('storage', onStorage)
  }
  listeners.add(l)
  return () => {
    listeners.delete(l)
    if (listeners.size > 0) return
    matchMedia('(prefers-color-scheme: light)').removeEventListener('change', apply)
    window.removeEventListener('storage', onStorage)
  }
}

/** Another tab has chosen. */
const onStorage = (e: StorageEvent) => e.key === KEY && changed(read())

export const useTheme = () => ({ preference: useSyncExternalStore(subscribe, () => preference), setPreference: setTheme })
