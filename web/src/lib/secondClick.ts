import { pressedKey } from './focus'
import { DOUBLE_CLICK } from './motion'

let at = { x: 0, y: 0 }
if (typeof window !== 'undefined') window.addEventListener('pointerdown', (e) => (at = { x: e.clientX, y: e.clientY }), true)

/** How far apart the two halves of a double click may be, in px. */
const NEAR = 6

/**
 * What was pressed goes at once and something else lies there: the second half of a double click is not
 * meant for it, and nobody hears it.
 */
export function swallowSecond() {
  if (pressedKey()) return
  const { x, y } = at
  const until = performance.now() + DOUBLE_CLICK
  const events = ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click'] as const
  const stop = () => events.forEach((name) => window.removeEventListener(name, hear, true))
  const hear = (e: MouseEvent) => {
    if (e.timeStamp > until) return stop()
    if (Math.abs(e.clientX - x) > NEAR || Math.abs(e.clientY - y) > NEAR) return
    e.preventDefault()
    e.stopImmediatePropagation()
    if (e.type === 'click') stop()
  }
  // Once the press that chose is over.
  setTimeout(() => events.forEach((name) => window.addEventListener(name, hear, true)))
}
