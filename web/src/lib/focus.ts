/** Whether the last thing pressed was a key. */
let byKey = false
if (typeof window !== 'undefined') {
  window.addEventListener('keydown', () => (byKey = true), true)
  window.addEventListener('pointerdown', () => (byKey = false), true)
}

/** Gives the focus back to what had it. Its ring shows only to somebody who works with keys, and the page stays where it is. */
export const giveFocusBack = (to: HTMLElement) => to.focus({ preventScroll: true, focusVisible: byKey })
