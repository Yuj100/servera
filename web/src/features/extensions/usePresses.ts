import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import type { Extension, PressInput, PressOrder, ViewButton, ViewPlace } from '@/lib/extensions'
import { keys } from '@/lib/queries'
import { carryOut, newKey, type Outcome } from './pressing'
import { asks, buttonId, placeId, wayOf } from './view/screen'
import { wayLink } from './view/ways'

/** What is said where something was pressed. */
export interface Said {
  tone: 'danger' | 'warning'
  text: string
}

export interface Presses {
  busy: (b: ViewButton) => boolean
  /** One of a place's buttons has been working for a while: the page may be left, and it goes on. */
  late: (at: Pick<ViewButton, 'block' | 'row'>) => boolean
  said: (at: Pick<ViewButton, 'block' | 'row'>) => Said | undefined
  /** `here` says whether the dialog it was pressed in is still open. */
  press: (b: ViewButton, input?: PressInput, here?: () => boolean) => Promise<Outcome>
}

/** After this long a press says that it is still under way. */
const LATE_MS = 5000
const CHANGED = 'The page had changed, so nothing was done. Look at it again.'

const line = (id: string) => ({
  send: (order: PressOrder) => api.pressExtension(id, order),
  ask: (press: string) => api.extensionPress(id, press),
  wait: (ms: number) => new Promise((done) => setTimeout(done, ms)),
  now: () => Date.now(),
})

/**
 * The buttons of one page of an extension. A press goes on when the page or its dialog is left; how it
 * ended is then said in a message instead of at the button.
 */
export function usePresses({ id, name }: Pick<Extension, 'id' | 'name'>, page: string): Presses {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [under, setUnder] = useState<Record<string, { place: string; late: boolean }>>({})
  const [said, setSaid] = useState<Record<string, Said>>({})
  /** Orders nobody answered: pressed again, each is still the same press. */
  const unsent = useRef(new Map<string, string>())
  const there = useRef(true)
  useEffect(() => {
    there.current = true
    return () => void (there.current = false)
  }, [])

  const open = useCallback(
    (place: ViewPlace) => {
      const way = wayOf(place)
      if (!way) return
      if (way.to !== 'link') return void navigate(wayLink(id, way))
      // A browser opens nothing by itself some time after a press: then the message has the button.
      const tab = window.open(way.url, '_blank')
      if (tab) tab.opener = null
      else toast(new URL(way.url).host, { duration: 20_000, action: { label: 'Open', onClick: () => window.open(way.url, '_blank', 'noopener') } })
    },
    [id, navigate],
  )

  const press = useCallback(
    async (b: ViewButton, input?: PressInput, here: () => boolean = () => true) => {
      const [button, place] = [buttonId(b), placeId(b)]
      const order: Omit<PressOrder, 'key'> = { page, action: b.action, block: b.block, row: b.row, seen: b.seen, input }
      const same = JSON.stringify(order)
      const key = unsent.current.get(same) ?? newKey()
      setSaid(({ [place]: _, ...rest }) => rest)
      setUnder((u) => ({ ...u, [button]: { place, late: false } }))
      const slow = setTimeout(() => setUnder((u) => (button in u ? { ...u, [button]: { place, late: true } } : u)), LATE_MS)
      const end = await carryOut({ key, ...order }, line(id))
      clearTimeout(slow)
      if (end.is === 'unsent') unsent.current.set(same, key)
      else unsent.current.delete(same)
      if (end.is === 'changed') await qc.invalidateQueries({ queryKey: keys.extensionPage(id, page) })
      else void qc.invalidateQueries({ queryKey: keys.extension(id) })
      setUnder(({ [button]: _, ...rest }) => rest)

      const stayed = there.current && here()
      if (end.is === 'done') {
        if (end.say) toast(end.say)
        // Whoever has gone on is not taken away from where they are.
        if (end.open && stayed) open(end.open)
        return end
      }
      const why = end.is === 'changed' ? CHANGED : (end.say ?? Object.values(end.is === 'failed' ? (end.fields ?? {}) : {})[0] ?? '')
      if (!stayed) toast.error(name, { description: why, duration: 10_000 })
      // A dialog says it itself, unless what it asks is no longer what the page says.
      else if (!asks(b) || end.is === 'changed') setSaid((s) => ({ ...s, [place]: { tone: end.is === 'failed' || end.is === 'unsent' ? 'danger' : 'warning', text: why } }))
      return end
    },
    [id, name, page, qc, open],
  )

  return useMemo(
    () => ({
      busy: (b) => buttonId(b) in under,
      late: (at) => Object.values(under).some((u) => u.place === placeId(at) && u.late),
      said: (at) => said[placeId(at)],
      press,
    }),
    [under, said, press],
  )
}
