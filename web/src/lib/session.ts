import { useSyncExternalStore } from 'react'

// A session that ends while a page is open leaves that page as it is, with everything typed on it. The
// sign-in comes over it (app/SignInAgain.tsx), and what was asked for meanwhile waits: it goes on once the
// same person is back. Nothing of it is written anywhere.

let pages = 0
let ended: { back: Promise<boolean>; settle: (back: boolean) => void } | undefined
let signIns = 0
let typed = false
let strange = false
const watchers = new Set<() => void>()
const tell = () => watchers.forEach((w) => w())
const watch = (w: () => void) => {
  watchers.add(w)
  return () => void watchers.delete(w)
}
if (typeof window !== 'undefined') {
  window.addEventListener('input', () => (typed = true), { capture: true, once: true })
  // Before all that ask whether to stay: they are called in the order they came.
  window.addEventListener('beforeunload', (e) => strange && e.stopImmediatePropagation())
}

/** A page of the product is open, and can wait for a sign-in. Returns what says that it is gone. */
export function pageStands() {
  pages++
  return () => {
    if (--pages === 0) settle(false)
  }
}
export const isPageOpen = () => pages > 0

export const hasSessionEnded = () => !!ended

/** Asks for the sign-in over the page. True once the same person is back, false when the page was left instead. */
export function endSession(): Promise<boolean> {
  if (!ended) {
    let settle = (_back: boolean) => {}
    const back = new Promise<boolean>((done) => (settle = done))
    ended = { back, settle }
    tell()
  }
  return ended.back
}

function settle(back: boolean) {
  if (!ended) return
  const { settle } = ended
  ended = undefined
  if (back) signIns++
  tell()
  settle(back)
}
/** The one whose page it is has signed in again. */
export const resumeSession = () => settle(true)
/** Somebody else has signed in: the page is new for them. What was typed is not theirs, so nobody asks about it. */
export function startAnew() {
  strange = true
  window.location.reload()
}

export const useSessionEnded = () => useSyncExternalStore(watch, hasSessionEnded)
/** How often somebody signed in again on this page: a stream that was refused is opened anew. */
export const useSignIns = () => useSyncExternalStore(watch, () => signIns)

/** Leaving this window would lose something: what was typed in it, or what a page asks about before it goes. */
export const holdsSomething = () => typed || !window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
