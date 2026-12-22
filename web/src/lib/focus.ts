let byKey = false
/** Whether the last thing pressed was a key. Only then does the focus show where it went. */
export const pressedKey = () => byKey
/** The pane around whatever had the focus; what is one without looking like it says data-pane. */
const paneOf = new WeakMap<EventTarget, HTMLElement>()
if (typeof window !== 'undefined') {
  window.addEventListener('keydown', () => (byKey = true), true)
  window.addEventListener('pointerdown', () => (byKey = false), true)
  window.addEventListener('focusin', (e) => {
    const pane = e.target instanceof Element && e.target.closest<HTMLElement>('.pane, [data-pane]')
    if (pane) paneOf.set(e.target, pane)
  })
}

/**
 * Gives the focus back to what had it. Its ring shows only to somebody who works with keys, and the page
 * stays where it is. When it is gone, as the row of what was just deleted, Tab goes on in its pane.
 */
export function giveFocusBack(to: HTMLElement) {
  const pane = paneOf.get(to)
  if (to.isConnected || !pane?.isConnected) return to.focus({ preventScroll: true, focusVisible: byKey })
  pane.tabIndex = -1
  pane.focus({ preventScroll: true, focusVisible: false })
}
