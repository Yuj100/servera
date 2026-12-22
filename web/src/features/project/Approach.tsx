import { useLayoutEffect, useRef, useState, type ReactNode, type SyntheticEvent } from 'react'
import { flushSync } from 'react-dom'
import { focusPage } from '@/lib/focus'
import { DOUBLE_CLICK, still } from '@/lib/motion'

const COME = { duration: 440, easing: 'cubic-bezier(0.22, 1, 0.36, 1)', fill: 'both' as const }
const LEAVE = { duration: 320, easing: 'cubic-bezier(0.4, 0, 0.2, 1)', fill: 'both' as const }
/** How much nearer the map behind comes. */
const NEARER = 1.18

/** The card a page grows out of and goes back into; cards mark themselves with `data-approach`. */
const cardOf = (key: string) => document.querySelector<HTMLElement>(`[data-approach="${CSS.escape(key)}"]`)

/**
 * Coming closer (experience.md, "Motion"): the card that was pressed grows until it is the page, and
 * going back it shrinks to its place, while the map behind it comes nearer and moves away again. It can
 * be turned around at any moment, and goes on from where it is. An address opened directly, and a
 * window with reduced motion, shows the page at once.
 */
export function Approach({
  openKey,
  stage,
  children,
}: {
  /** What is open: the `data-approach` of its card. */
  openKey: string | undefined
  /** What lies behind the page. */
  stage: React.RefObject<HTMLElement | null>
  children: ReactNode
}) {
  // The page stays as it was while it leaves.
  const [held, setHeld] = useState({ key: openKey, node: children })
  if (openKey && (held.key !== openKey || held.node !== children)) setHeld({ key: openKey, node: children })
  const box = useRef<HTMLDivElement>(null)
  const ground = useRef<HTMLDivElement>(null)
  const page = useRef<HTMLDivElement>(null)
  const was = useRef(openKey)
  const moving = useRef<{ key: string; stop: () => void } | null>(null)
  const came = useRef(-DOUBLE_CLICK)

  useLayoutEffect(() => {
    const from = was.current
    was.current = openKey
    if (from === openKey) return
    const key = (openKey ?? from)!
    const card = cardOf(key)
    const at = document.activeElement
    // Of what was deleted there is no card to go back to.
    if (!openKey) {
      if (card) card.focus({ preventScroll: true })
      else focusPage()
    }
    // Also from a dialog that leaves, as Add's.
    else if (!from || at === document.body || at?.closest('[role=dialog]')) page.current?.focus({ preventScroll: true })
    if (openKey && !from) came.current = performance.now()
    const gone = () => setHeld({ key: undefined, node: null })
    const parts = box.current && ground.current && page.current && stage.current && { box: box.current, ground: ground.current, page: page.current, stage: stage.current }
    if (!parts || still()) {
      moving.current?.stop()
      moving.current = null
      if (!openKey) gone()
      return
    }
    // One service to the next beside it: the same distance, so the page is the next one at once, as a tab is.
    if (openKey && from) return

    // Where everything is seen this moment: it may be under way to somewhere else.
    const before = moving.current
    const seen = card && placeOf(card, parts.box)
    const now = before && {
      ground: placeOf(parts.ground, parts.box),
      page: getComputedStyle(parts.page).opacity,
      face: parts.ground.firstElementChild ? getComputedStyle(parts.ground.firstElementChild).opacity : 0,
      stage: getComputedStyle(parts.stage).transform,
    }
    before?.stop()
    // Where the card rests.
    const there = card && placeOf(card, parts.box)
    if (now?.ground && before && before.key !== key) leaveAlone(now.ground, before.key, parts)

    const whole: Place = { left: 0, top: 0, width: parts.box.clientWidth, height: parts.box.clientHeight, corners: '0px', colour: getComputedStyle(parts.ground).backgroundColor, shadow: getComputedStyle(parts.ground).boxShadow }
    const turned = before?.key === key ? now : null
    const start = turned?.ground ?? (openKey ? seen : whole)
    const end = openKey ? whole : there
    const animations: Animation[] = []
    const play = (el: Element, frames: Keyframe[], timing: KeyframeAnimationOptions) => animations.push(el.animate(frames, timing))
    const timing = openKey ? COME : LEAVE

    if (start && end) {
      play(parts.ground, [groundAt(start), groundAt(end)], timing)
      play(parts.page, [{ clipPath: clipTo(start, parts.box) }, { clipPath: clipTo(end, parts.box) }], timing)
      // Until it lands the ground is the card.
      if (card) play(card, [{ opacity: 0 }, { opacity: 0 }], timing)
      if (openKey) play(parts.page, [{ opacity: turned?.page ?? 0 }, { opacity: 1 }], { duration: 240, delay: 60, easing: 'ease-out', fill: 'both' })
      else play(parts.page, [{ opacity: turned?.page ?? 1 }, { opacity: 0 }], { duration: 140, easing: 'ease-out', fill: 'both' })
      // What the card says goes with it for the first steps, and is there again before it lands.
      const face = card && faceOf(card, (there ?? start).width / card.offsetWidth)
      if (face) {
        parts.ground.append(face)
        if (openKey) play(face, [{ opacity: turned?.face ?? 1 }, { opacity: 0 }], { duration: 120, easing: 'ease-out', fill: 'both' })
        else play(face, [{ opacity: turned?.face ?? 0 }, { opacity: 1 }], { duration: 140, delay: 100, easing: 'ease-in-out', fill: 'both' })
      }
      // Around the middle of the card, written as a matrix so that a new card can take over from another.
      const at = there ?? end
      const nearer = `matrix(${NEARER}, 0, 0, ${NEARER}, ${(at.left + at.width / 2) * (1 - NEARER)}, ${(at.top + at.height / 2) * (1 - NEARER)})`
      const away = 'matrix(1, 0, 0, 1, 0, 0)'
      const origin = { transformOrigin: '0 0' }
      play(parts.stage, [{ transform: now ? now.stage : openKey ? away : nearer, ...origin }, { transform: openKey ? nearer : away, ...origin }], timing)
    } else {
      // Its card is not in the window.
      play(parts.box, [{ opacity: openKey ? 0 : 1 }, { opacity: openKey ? 1 : 0 }], { duration: openKey ? 220 : 140, easing: 'ease-out', fill: 'both' })
    }

    const stop = () => {
      animations.forEach((a) => a.cancel())
      parts.ground.replaceChildren()
    }
    moving.current = { key, stop }
    Promise.all(animations.map((a) => a.finished)).then(
      () => {
        moving.current = null
        // The page goes first: without its animations it is whole again, and would be seen once more.
        if (!openKey) flushSync(gone)
        stop()
      },
      () => {}, // turned around: whoever did that goes on from there
    )
  }, [openKey, stage])

  if (!held.key) return null
  // The second half of a double click on the card is not meant for what lies there now.
  const early = (e: SyntheticEvent) => {
    if (e.timeStamp - came.current > DOUBLE_CLICK) return
    e.preventDefault()
    e.stopPropagation()
  }
  return (
    <div ref={box} inert={!openKey} className={openKey ? 'absolute inset-0 z-20' : 'pointer-events-none absolute inset-0 z-20'}>
      <div ref={ground} aria-hidden className="absolute top-0 left-0 size-full bg-bg shadow-sheet" />
      <div ref={page} tabIndex={-1} onPointerDownCapture={early} onClickCapture={early} className="absolute inset-0 pt-14 outline-none">
        {held.node}
      </div>
    </div>
  )
}

/** A card's place in the window, or the whole of it, and how the ground looks there. */
interface Place {
  left: number
  top: number
  width: number
  height: number
  corners: string
  colour: string
  shadow: string
}

/** Where an element is seen, or null when it is outside the window. */
function placeOf(el: HTMLElement, box: HTMLElement): Place | null {
  const r = el.getBoundingClientRect()
  const area = box.getBoundingClientRect()
  if (!r.width || r.right < area.left || r.left > area.right || r.bottom < area.top || r.top > area.bottom) return null
  const style = getComputedStyle(el)
  const zoom = r.width / el.offsetWidth
  // A volume's upper edge is drawn up under its card.
  const covered = Math.max(0, -parseFloat(style.marginTop)) * zoom
  return {
    left: r.left - area.left,
    top: r.top - area.top + covered,
    width: r.width,
    height: r.height - covered,
    corners: style.borderRadius.replace(/[\d.]+px/g, (px) => `${parseFloat(px) * zoom}px`),
    colour: style.backgroundColor,
    shadow: style.boxShadow,
  }
}

const groundAt = ({ left, top, width, height, corners, colour, shadow }: Place): Keyframe => ({
  left: `${left}px`,
  top: `${top}px`,
  width: `${width}px`,
  height: `${height}px`,
  borderRadius: corners,
  backgroundColor: colour,
  boxShadow: shadow,
})

/** The page shows only on the ground that carries it. */
const clipTo = ({ left, top, width, height, corners }: Place, box: HTMLElement) =>
  `inset(${top}px ${box.clientWidth - left - width}px ${box.clientHeight - top - height}px ${left}px round ${corners})`

/** What a card says, to lie on the ground while that is still the card, or is it again. */
function faceOf(card: HTMLElement, zoom: number): HTMLElement {
  const face = card.cloneNode(true) as HTMLElement
  face.removeAttribute('data-approach')
  face.removeAttribute('data-card')
  const map = card.closest<HTMLElement>('.map')
  const holder = document.createElement('div')
  holder.className = 'map card-face'
  holder.dataset.distance = map?.dataset.distance
  holder.style.setProperty('--zoom', map?.style.getPropertyValue('--zoom') || '1')
  // As wide as the card from the first step to the last, so its words break where they do on it.
  const { width, height } = getComputedStyle(card)
  Object.assign(holder.style, { width, height, transform: `scale(${zoom})` })
  holder.append(face)
  return holder
}

/** A page on its way back when the next card is pressed: it finishes by itself. */
function leaveAlone(from: Place, key: string, { box, ground }: { box: HTMLElement; ground: HTMLElement }) {
  const card = cardOf(key)
  const to = card && placeOf(card, box)
  if (!to) return
  const rest = ground.cloneNode() as HTMLElement
  box.insertBefore(rest, box.firstChild)
  const back = rest.animate([groundAt(from), { ...groundAt(to), offset: 0.8 }, { ...groundAt(to), opacity: 0 }], { duration: 220, easing: LEAVE.easing, fill: 'both' })
  back.onfinish = () => rest.remove()
}
