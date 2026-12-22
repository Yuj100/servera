import { createContext, useContext, useState, useSyncExternalStore } from 'react'

/** What someone points at, on every chart of a page at once. */
export interface Pointed {
  /** The moment, in milliseconds; nothing while nobody points at a chart. */
  at: number | null
  /** The chart it is pointed at in: the only one that says its values. */
  chart: string | null
  /** The line that is lit while the others step back. */
  line: string | null
}

const NOTHING: Pointed = { at: null, chart: null, line: null }

export interface Clock {
  now: () => Pointed
  point: (p: Partial<Pointed>) => void
  clear: () => void
  subscribe: (changed: () => void) => () => void
}

function createClock(): Clock {
  let now = NOTHING
  const listeners = new Set<() => void>()
  const set = (next: Pointed) => {
    if (next.at === now.at && next.chart === now.chart && next.line === now.line) return
    now = next
    listeners.forEach((f) => f())
  }
  return {
    now: () => now,
    point: (p) => set({ ...now, ...p }),
    clear: () => set(NOTHING),
    subscribe: (changed) => {
      listeners.add(changed)
      return () => listeners.delete(changed)
    },
  }
}

/** The one clock of a page: a moment pointed at in one chart is marked in all of them. */
export const ClockContext = createContext<Clock | null>(null)

/** A clock of one's own, for a page to hand to its charts. */
export const useNewClock = (): Clock => useState(createClock)[0]

/** The page's clock; a chart that stands alone has its own. */
export function useClock(): Clock {
  const own = useNewClock()
  return useContext(ClockContext) ?? own
}

export const usePointed = (clock: Clock): Pointed => useSyncExternalStore(clock.subscribe, clock.now)
