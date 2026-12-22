// What a terminal gets for the keys that a touch screen's keyboard does not have.

export const KEYS = ['esc', 'tab', 'ctrl', 'left', 'down', 'up', 'right'] as const
export type TerminalKey = Exclude<(typeof KEYS)[number], 'ctrl'>

const ARROWS = { up: 'A', down: 'B', right: 'C', left: 'D' }

/** `application`: a program asked for the arrows in its own way, as vi and less do. */
export function sequence(key: TerminalKey, { ctrl = false, application = false } = {}): string {
  if (key === 'esc') return '\x1b'
  if (key === 'tab') return '\t'
  return ctrl ? `\x1b[1;5${ARROWS[key]}` : `\x1b${application ? 'O' : '['}${ARROWS[key]}`
}

/** A letter typed while Ctrl is held: c is what stops a program. What has no such meaning goes as it is. */
export function withCtrl(typed: string): string {
  if (!/^[a-z@[\\\]^_ ]$/i.test(typed)) return typed
  return typed === ' ' ? '\0' : String.fromCharCode(typed.toUpperCase().charCodeAt(0) & 31)
}
