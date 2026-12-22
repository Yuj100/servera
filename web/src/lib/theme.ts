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

// The device is followed, and another tab's choice, for as long as the window is open: whether or not
// anything in it shows the choice.
if (typeof window !== 'undefined') {
  matchMedia('(prefers-color-scheme: light)').addEventListener('change', apply)
  window.addEventListener('storage', (e) => e.key === KEY && changed(read()))
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => void listeners.delete(l)
}

export const useTheme = () => ({ preference: useSyncExternalStore(subscribe, () => preference), setPreference: setTheme })
