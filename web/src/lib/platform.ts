export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.userAgent)
export const modKey = isMac ? '⌘' : 'Ctrl'

/** True when a keyboard event comes from a text field, where global shortcuts must not fire. */
export function isTypingTarget(target: EventTarget | null): boolean {
  const t = target as HTMLElement | null
  if (!t) return false
  return t.isContentEditable || t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT'
}

/** For a menu's onCloseAutoFocus: the focus stays in the field that an entry opened, and does not go back to the button. */
export function stayInField(e: Event) {
  if (isTypingTarget(document.activeElement)) e.preventDefault()
}

/**
 * True while a layer above the page is open (a dialog, a menu, a picker): Escape closes that layer
 * first, not the sheet under it. Read when the key is pressed, before the layer unmounts. A tooltip
 * is no layer: it goes with whatever the key does.
 */
export function overlayOpen(): boolean {
  return !!document.querySelector('[role="dialog"],[role="alertdialog"],[data-radix-popper-content-wrapper]:not(:has([role="tooltip"]))')
}
