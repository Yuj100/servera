let byKey = false
/** Whether the last thing pressed was a key. Only then does the focus show where it went. */
export const pressedKey = () => byKey
/** What was given the focus back without its ring. */
let quiet: HTMLElement | null = null
/** The pane around whatever had the focus; what is one without looking like it says data-pane. */
const paneOf = new WeakMap<EventTarget, HTMLElement>()
if (typeof window !== 'undefined') {
  window.addEventListener('keydown', () => (byKey = true), true)
  window.addEventListener('pointerdown', () => (byKey = false), true)
  window.addEventListener('focusin', (e) => {
    // A row that changes its place loses the focus and gets it back from React, which has the browser draw the ring.
    if (quiet && e.target === quiet && !byKey && quiet.matches(':focus-visible')) {
      quiet.blur()
      quiet.focus({ preventScroll: true, focusVisible: false })
    }
    const pane = e.target instanceof Element && e.target.closest<HTMLElement>('.pane, [data-pane]')
    if (pane) paneOf.set(e.target, pane)
  })
}

/** What has the focus, to give it back later; for an item of a menu, which will be gone, its button. */
export function focused(): Element | null {
  const at = document.activeElement
  const menu = at?.closest('[role=menu]')
  return (menu && document.getElementById(menu.getAttribute('aria-labelledby') ?? '')) || at
}

/**
 * Gives the focus back to what had it. Its ring shows only to somebody who works with keys, and the page
 * stays where it is. When it is gone, as the row of what was just deleted, Tab goes on in its pane, and
 * when that is gone too, in the page.
 */
export function giveFocusBack(to: HTMLElement) {
  const pane = paneOf.get(to)
  // A field shows its ring however it is reached.
  quiet = byKey || to.matches('input, textarea, select, [contenteditable]') ? null : to
  if (to.isConnected) return to.focus({ preventScroll: true, focusVisible: byKey })
  if (!pane?.isConnected) return focusPage()
  pane.tabIndex = -1
  pane.focus({ preventScroll: true, focusVisible: false })
}

/** To the page itself, from where Tab goes to the first thing in it: what had the focus is gone for good. */
export const focusPage = () => document.getElementById('main')?.focus({ preventScroll: true, focusVisible: false })
