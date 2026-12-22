import { useCallback, useEffect, useLayoutEffect, useRef, useState, type PointerEvent as Press } from 'react'

const EASE = 'cubic-bezier(0.22, 1, 0.36, 1)'
/** How far a press moves before it is a drag, in pixels. */
const STARTS = 4
/** How near its edge the page scrolls. */
const EDGE = 72
/** The least time between two changes of place, so that blocks of two widths do not trade places forever. */
const REST = 120

interface Spot {
  x: number
  y: number
}

const still = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

/** How far a glide still is from where it ends. */
function onTheWay(el: HTMLElement): Spot {
  const t = new DOMMatrix(getComputedStyle(el).transform)
  return { x: t.e, y: t.f }
}

function glide(el: HTMLElement, x: number, y: number, duration: number) {
  if (still() || Math.abs(x) + Math.abs(y) < 1) return
  el.getAnimations().forEach((a) => a instanceof CSSAnimation || a.cancel())
  el.animate([{ transform: `translate(${x}px, ${y}px)` }, { transform: 'none' }], { duration, easing: EASE })
}

const listed = (ids: string[]) => ids.join('\n')

/**
 * Arranges the blocks of a grid by hand: a held one follows the pointer, the others make room, and
 * whatever moves them, by hand or not, they glide. Each block is a child of the grid with its id in
 * `data-block`, and is held by whatever calls `hold`. `shape` says what else decides where they
 * stand, such as which of them are wide.
 */
export function useDrag(ids: string[], shape: string, onDrop: (ids: string[]) => void) {
  const grid = useRef<HTMLDivElement>(null)
  const given = listed(ids)
  // The order of the hand holds until the page has it, or has another.
  const [own, setOwn] = useState<{ ids: string[]; over: string } | null>(null)
  if (own && own.over !== given) setOwn(null)
  const now = own?.over === given ? own.ids : ids
  const [held, setHeld] = useState<string | null>(null)
  const drag = useRef<({ id: string; dx: number; dy: number; since: number } & Spot) | null>(null)
  const released = useRef<({ id: string } & Spot) | null>(null)
  const seen = useRef(new Map<string, Spot>())
  const latest = useRef({ now, given, onDrop })
  useLayoutEffect(() => {
    latest.current = { now, given, onDrop }
  })

  const block = useCallback((id: string) => grid.current?.querySelector<HTMLElement>(`:scope > [data-block="${CSS.escape(id)}"]`) ?? null, [])

  /** Puts the held block under the pointer, and gives it the place whose middle is nearest to its own. */
  const follow = useCallback(() => {
    const d = drag.current
    const el = d && block(d.id)
    if (!d || !el || !grid.current) return
    const g = grid.current.getBoundingClientRect()
    const [x, y] = [d.x - d.dx - g.left, d.y - d.dy - g.top]
    el.style.transform = `translate(${x - el.offsetLeft}px, ${y - el.offsetTop}px)`
    if (performance.now() - d.since < REST) return
    const order = latest.current.now
    let near = d.id
    let best = Infinity
    for (const id of order) {
      const e = block(id)
      if (!e) continue
      const far = Math.hypot(e.offsetLeft + (e.offsetWidth - el.offsetWidth) / 2 - x, e.offsetTop + (e.offsetHeight - el.offsetHeight) / 2 - y)
      if (far < best) [near, best] = [id, far]
    }
    if (near === d.id) return
    d.since = performance.now()
    const rest = order.filter((id) => id !== d.id)
    const to = order.indexOf(near)
    setOwn({ ids: [...rest.slice(0, to), d.id, ...rest.slice(to)], over: latest.current.given })
  }, [block])

  // Whatever moved them, each block glides from where it was seen to its new place.
  const key = listed(now)
  useLayoutEffect(() => {
    const before = seen.current
    seen.current = new Map()
    for (const id of key.split('\n')) {
      const el = block(id)
      if (!el) continue
      seen.current.set(id, { x: el.offsetLeft, y: el.offsetTop })
      const was = before.get(id)
      if (!was || id === drag.current?.id || id === released.current?.id) continue
      const way = onTheWay(el)
      glide(el, was.x + way.x - el.offsetLeft, was.y + way.y - el.offsetTop, 280)
    }
    follow()
  }, [key, shape, block, follow])

  // One that was let go glides from the hand to its place.
  useLayoutEffect(() => {
    const from = released.current
    released.current = null
    const el = from && !held && block(from.id)
    if (el) glide(el, from.x - el.offsetLeft, from.y - el.offsetTop, 220)
  }, [held, block])

  const stop = useRef<() => void>(undefined)
  useEffect(() => () => stop.current?.(), [])

  const hold = useCallback(
    (e: Press<HTMLElement>, id: string) => {
      const el = block(id)
      if (!el || e.button !== 0 || (e.target as Element).closest('button, a')) return
      const r = el.getBoundingClientRect()
      const { pointerId } = e
      const from = { x: e.clientX, y: e.clientY }
      let page: HTMLElement | null = el.parentElement
      while (page && !/auto|scroll/.test(getComputedStyle(page).overflowY)) page = page.parentElement
      let frame = 0

      const tick = () => {
        const d = drag.current
        if (!d) return
        if (page) {
          const p = page.getBoundingClientRect()
          page.scrollTop += (Math.min(0, d.y - p.top - EDGE) + Math.max(0, d.y - p.bottom + EDGE)) / 6
        }
        follow()
        frame = requestAnimationFrame(tick)
      }
      const move = (m: PointerEvent) => {
        if (m.pointerId !== pointerId) return
        const at = { x: m.clientX, y: m.clientY }
        if (drag.current) Object.assign(drag.current, at)
        else if (Math.hypot(at.x - from.x, at.y - from.y) >= STARTS) {
          drag.current = { id, dx: from.x - r.left, dy: from.y - r.top, since: 0, ...at }
          setHeld(id)
          frame = requestAnimationFrame(tick)
        }
      }
      const end = (keep: boolean) => {
        cancelAnimationFrame(frame)
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', up)
        window.removeEventListener('pointercancel', away)
        window.removeEventListener('keydown', escape, true)
        stop.current = undefined
        if (!drag.current) return
        const way = onTheWay(el)
        released.current = { id, x: el.offsetLeft + way.x, y: el.offsetTop + way.y }
        drag.current = null
        el.style.transform = ''
        setHeld(null)
        const { now, given, onDrop } = latest.current
        if (keep && listed(now) !== given) onDrop(now)
        else setOwn(null)
      }
      const up = (m: PointerEvent) => m.pointerId === pointerId && end(true)
      const away = (m: PointerEvent) => m.pointerId === pointerId && end(false)
      const escape = (k: KeyboardEvent) => {
        if (k.key !== 'Escape' || !drag.current) return
        k.preventDefault()
        k.stopPropagation()
        end(false)
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', up)
      window.addEventListener('pointercancel', away)
      window.addEventListener('keydown', escape, true)
      stop.current = () => end(false)
    },
    [block, follow],
  )

  return { grid, order: now, held, hold }
}
