import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'

const COME = { duration: 440, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' }
const LEAVE = { duration: 320, easing: 'cubic-bezier(0.4, 0, 0.2, 1)' }

/** The card a page grows out of and goes back into; cards mark themselves with `data-approach`. */
const cardOf = (key: string) => document.querySelector<HTMLElement>(`[data-approach="${CSS.escape(key)}"]`)

/**
 * Coming closer (experience.md, "Motion"): the card that was pressed grows until it is the page, and
 * going back it shrinks to its place, while the map behind it comes nearer and moves away again. An
 * address opened directly, and a window with reduced motion, shows the page at once.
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

  useLayoutEffect(() => {
    const from = was.current
    was.current = openKey
    if (from === openKey) return
    const gone = () => setHeld({ key: undefined, node: null })
    const card = cardOf((openKey ?? from)!)
    const area = box.current?.getBoundingClientRect()
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches || !area || !page.current || !ground.current) {
      if (!openKey) gone()
      return
    }
    if (openKey && from) {
      // One service to the next beside it: the same distance, so only the page changes.
      page.current.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, easing: 'ease' })
      return
    }
    if (openKey) page.current.focus({ preventScroll: true })
    const r = card?.getBoundingClientRect()
    if (!r?.width) {
      const fade = page.current.parentElement!.animate(openKey ? [{ opacity: 0 }, {}] : [{}, { opacity: 0 }], { duration: 220, fill: 'forwards' })
      if (!openKey) fade.onfinish = gone
      return
    }
    const small = {
      left: `${r.left - area.left}px`,
      top: `${r.top - area.top}px`,
      width: `${r.width}px`,
      height: `${r.height}px`,
      borderRadius: 'var(--radius-card)',
    }
    const large = { left: '0px', top: '0px', width: `${area.width}px`, height: `${area.height}px`, borderRadius: '0px' }
    // The page shows only on the ground that carries it.
    const at = { left: r.left - area.left, top: r.top - area.top }
    const clip = `inset(${at.top}px ${area.width - at.left - r.width}px ${area.height - at.top - r.height}px ${at.left}px round 20px)`
    const whole = 'inset(0px 0px 0px 0px round 0px)'
    const s = stage.current
    const origin = { transformOrigin: `${r.left + r.width / 2 - area.left}px ${r.top + r.height / 2 - area.top}px` }
    if (openKey) {
      ground.current.animate([small, large], COME)
      page.current.animate([{ clipPath: clip }, { clipPath: whole }], COME)
      page.current.animate([{ opacity: 0 }, { opacity: 0, offset: 0.15 }, { opacity: 1 }], COME)
      s?.animate([{ transform: 'none', ...origin }, { transform: 'scale(1.18)', ...origin }], COME)
      return
    }
    page.current.animate([{ clipPath: whole }, { clipPath: clip }], { ...LEAVE, fill: 'forwards' })
    page.current.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 140, fill: 'forwards', easing: 'ease-out' })
    s?.animate([{ transform: 'scale(1.18)', ...origin }, { transform: 'none', ...origin }], LEAVE)
    const back = ground.current.animate([{ ...large, opacity: 1 }, { ...small, opacity: 1, offset: 0.8 }, { ...small, opacity: 0 }], { ...LEAVE, fill: 'forwards' })
    back.onfinish = gone
    card?.closest<HTMLElement>('.react-flow__node')?.focus({ preventScroll: true })
    return () => back.cancel()
  }, [openKey, stage])

  if (!held.key) return null
  return (
    <div ref={box} className={openKey ? 'absolute inset-0 z-20' : 'pointer-events-none absolute inset-0 z-20'}>
      <div ref={ground} aria-hidden className="absolute top-0 left-0 size-full bg-bg shadow-sheet" />
      <div ref={page} tabIndex={-1} className="absolute inset-0 pt-14 outline-none">
        {held.node}
      </div>
    </div>
  )
}
