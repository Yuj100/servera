import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { saving } from '@/lib/saving'
import type { VariablesPatch } from '@/lib/types'
import { editOf, onTop, touched, type Edit, type VariableList } from './model'

interface Flying extends Edit {
  id: number
  /** The server took it; the list it answers with is still on its way. */
  taken: boolean
}

/** Lets what is sent for a name wait for what was sent for it before, whatever became of that. */
export function oneAtATime() {
  const last = new Map<string, Promise<unknown>>()
  return <T>(names: string[], send: () => Promise<T>): Promise<T> => {
    const mine = saving(Promise.all(names.map((n) => last.get(n))).then(send))
    const over = mine.catch(() => {})
    for (const n of names) last.set(n, over)
    return mine
  }
}

/**
 * Edits that show at once. The list is what the server last said with the edits on top that it has not
 * answered yet, so a slow answer never brings an old value back, and a refused edit is simply gone.
 */
export function useEdits(
  list: VariableList | undefined,
  { deployed, send, settled }: { deployed: boolean; send: (patch: VariablesPatch) => Promise<unknown>; settled: () => Promise<unknown> },
) {
  const [flying, setFlying] = useState<Flying[]>([])
  const now = useMemo(() => list && onTop(list, flying, deployed), [list, flying, deployed])
  const latest = useRef(now)
  useEffect(() => void (latest.current = now), [now])
  const last = useRef(0)
  // Two edits of one variable could reach the server the wrong way round.
  const [inTurn] = useState(oneAtATime)
  const edit = useCallback(
    async (patch: VariablesPatch) => {
      const id = ++last.current
      const mine = latest.current ? editOf(latest.current, patch, deployed) : { patch, did: {} }
      setFlying((f) => [...f, { ...mine, id, taken: false }])
      const land = () => setFlying((f) => f.filter((x) => x.id !== id))
      try {
        await inTurn(touched(patch), () => send(patch))
      } catch (e) {
        land()
        throw e
      }
      setFlying((f) => f.map((x) => (x.id === id ? { ...x, taken: true } : x)))
      // In a timer, as the queries tell of their answers in one: sooner, the old list would be back for a moment.
      void settled().finally(() => setTimeout(land))
    },
    [send, settled, inTurn, deployed],
  )
  const busy = useMemo(() => new Set(flying.filter((f) => !f.taken).flatMap((f) => [...Object.keys(f.patch.set ?? {}), ...(f.patch.seal ?? [])])), [flying])
  return { list: now, edit, busy, inTurn }
}

const none: ReadonlySet<string> = new Set()

/** Names that are marked for a moment: rows that are new, or were just saved. */
export function useMarked(ms: number): [ReadonlySet<string>, (names: string[]) => void] {
  const [names, setNames] = useState(none)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const mark = useCallback(
    (next: string[]) => {
      clearTimeout(timer.current)
      setNames(new Set(next))
      timer.current = setTimeout(() => setNames(none), ms)
    },
    [ms],
  )
  return [names, mark]
}

/** How many rows a list had the last time it was shown, so that waiting for it has the same height. */
export function useRowsLastTime(id: string, now: number | undefined): number {
  const key = `servera.rows.${id}`
  const [before] = useState(() => {
    try {
      return Number(sessionStorage.getItem(key)) || 4
    } catch {
      return 4
    }
  })
  useEffect(() => {
    if (now === undefined) return
    try {
      sessionStorage.setItem(key, String(now))
    } catch {
      // private mode: the next wait shows four rows
    }
  }, [key, now])
  return before
}
