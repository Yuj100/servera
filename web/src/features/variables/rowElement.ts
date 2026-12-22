import { overlayOpen } from '@/lib/platform'

const still = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

/** The row of a variable on the page. */
export const rowOf = (key: string) => document.querySelector<HTMLElement>(`[data-name="${key}"]`)

/** What has the focus in a row: its value, or Put Back where it has none. The words of a button have it in their button. */
const inRow = (row: Element) => row.querySelector<HTMLElement>('[data-value]') ?? row.querySelector<HTMLElement>('button') ?? row.closest('button')

/** Whether the last thing pressed was a key. Only then does the focus show where it went. */
let byKey = false
window.addEventListener('keydown', () => (byKey = true), true)
window.addEventListener('pointerdown', () => (byKey = false), true)

let latest = 0

/**
 * Keeps the focus where someone works while the rows change under it: when what had it is gone, in the
 * next moment, the row it goes on in gets it. Nothing else can say when that is: a row changes with
 * the edit, with the server's answer, or once a question has closed.
 */
export function follow(row: () => Element | null | undefined) {
  const mine = ++latest
  const end = performance.now() + 1000
  const step = () => {
    if (mine !== latest) return
    // Nothing has it, or only what the row stands in: a pane gets it from a question whose row is gone.
    const to = overlayOpen() ? null : row()
    const el = to && document.activeElement?.contains(to) ? inRow(to) : null
    if (el !== document.activeElement) el?.focus({ preventScroll: true, focusVisible: byKey })
    if (performance.now() < end) requestAnimationFrame(step)
  }
  requestAnimationFrame(step)
}

/** Whether it can be seen, below the bar and above the end of the window. */
export function inView(key: string): boolean {
  const at = rowOf(key)?.getBoundingClientRect()
  return !!at && at.top >= 56 && at.top < window.innerHeight - 56
}

/** Scrolls as little as it takes to see all of a row. */
export const show = (row: HTMLElement | null) => row?.scrollIntoView({ block: 'nearest', behavior: still() ? 'auto' : 'smooth' })

/*
 * How rows come and go: a new one takes its height, one that leaves gives it back first, so what
 * stands around it moves with it. Not a view transition: those lift the rows over everything that
 * floats on the page, and show the map that lies under it.
 */

/** The row's height is its own for the time it moves, whatever the least height of a row is. */
const folded = { height: '0px', minHeight: '0px', opacity: 0 }
const whole = (el: HTMLElement) => ({ height: `${el.offsetHeight}px`, minHeight: '0px', opacity: 1 })

function clipped(el: HTMLElement, animation: Animation) {
  el.style.overflow = 'clip'
  void animation.finished.catch(() => {}).then(() => (el.style.overflow = ''))
}

/** --transition-duration-surface and --ease-out-soft. Where nobody can see it, it is simply there. */
export function unfold(el: HTMLElement) {
  const { top, bottom } = el.getBoundingClientRect()
  if (still() || bottom < 0 || top > window.innerHeight) return
  clipped(el, el.animate([folded, whole(el)], { duration: 220, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }))
}

/** --transition-duration-press and --ease-in-soft. It stays folded until it is taken out. */
export async function fold(el: HTMLElement | null) {
  if (!el || still()) return
  el.style.overflow = 'clip'
  await el.animate([whole(el), folded], { duration: 160, easing: 'cubic-bezier(0.4, 0, 1, 1)', fill: 'forwards' }).finished.catch(() => {})
}

/** Keeps an element where it stands in the window while rows come above it, as far as its page scrolls. */
export function hold(el: HTMLElement | null) {
  let page = el?.parentElement
  while (page && !/auto|scroll/.test(getComputedStyle(page).overflowY)) page = page.parentElement
  if (!el || !page) return
  const at = el.getBoundingClientRect().top
  const end = performance.now() + 260 // as long as a row unfolds, and a frame more
  const step = () => {
    page.scrollTop += el.getBoundingClientRect().top - at
    if (performance.now() < end) requestAnimationFrame(step)
  }
  requestAnimationFrame(step)
}
