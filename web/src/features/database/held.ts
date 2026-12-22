import { useCallback, useMemo, useSyncExternalStore } from 'react'
import { allEdits, NONE, without, withTable, type Edits, type TableEdits } from './edits'

/*
 * Changes that wait to be applied, one set for each database, kept while the window is open: going to
 * another table, another place or another service and back loses none of them.
 */

type Press = Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>

/** ⌘S applies the changes, and a value that is still being typed with them. */
export const isApply = (e: Press) => (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key === 's'

interface Held {
  edits: Edits
  /** What the edits were before each step, the latest last. */
  before: Edits[]
}

const EMPTY: Held = { edits: {}, before: [] }
const STEPS = 100
const held = new Map<string, Held>()
const readers = new Set<() => void>()

const stay = (e: BeforeUnloadEvent) => e.preventDefault()

function set(id: string, next: Held) {
  held.set(id, next)
  // The browser asks before a window with changes in it closes.
  if ([...held.values()].some((h) => allEdits(h.edits) > 0)) window.addEventListener('beforeunload', stay)
  else window.removeEventListener('beforeunload', stay)
  for (const read of readers) read()
}

const subscribe = (read: () => void) => {
  readers.add(read)
  return () => void readers.delete(read)
}

export interface HeldEdits {
  edits: Edits
  /** The edits as they are at this moment, also in a key press that has just changed them. */
  now: () => Edits
  /** One step: changes a table's edits. */
  change: (table: string, step: (t: TableEdits) => TableEdits) => void
  /** Puts back what was before the last step. */
  undo: () => boolean
  discard: () => void
  /** Drops the edits that are in the database now: they can no longer be taken back here. */
  applied: (table: string, done: TableEdits) => void
}

export function useHeldEdits(serviceId: string, envId: string): HeldEdits {
  const id = `${serviceId}/${envId}`
  const { edits } = useSyncExternalStore(subscribe, () => held.get(id) ?? EMPTY)
  const step = useCallback(
    (next: (e: Edits) => Edits) => {
      const now = held.get(id) ?? EMPTY
      const then = next(now.edits)
      if (then !== now.edits) set(id, { edits: then, before: [...now.before, now.edits].slice(-STEPS) })
    },
    [id],
  )
  return useMemo(
    () => ({
      edits,
      now: () => (held.get(id) ?? EMPTY).edits,
      change: (table, fn) => step((e) => withTable(e, table, fn(e[table] ?? NONE))),
      undo: () => {
        const now = held.get(id) ?? EMPTY
        const last = now.before.at(-1)
        if (last) set(id, { edits: last, before: now.before.slice(0, -1) })
        return !!last
      },
      discard: () => step(() => ({})),
      applied: (table, done) => {
        const now = held.get(id) ?? EMPTY
        set(id, { edits: withTable(now.edits, table, without(now.edits[table] ?? NONE, done)), before: [] })
      },
    }),
    [id, edits, step],
  )
}
