import { useEffect, useEffectEvent, useId, useLayoutEffect, useRef, useState, type ReactNode, type SyntheticEvent } from 'react'
import { BackArrow } from '@/components/ui/BackArrow'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import { DOUBLE_CLICK, still } from '@/lib/motion'

/**
 * One step closer still, over the page it was opened from: a deployment, a terminal. The arrow or
 * Escape goes back; the page underneath kept its place, and hears nothing meanwhile. It covers what stands
 * before it. `atOnce`: it is there with its page, as when its address is opened, so it does not come up over it.
 */
export function Closer({ title, aside, atOnce = false, leads = false, onClose, children }: { title: ReactNode; aside?: ReactNode; atOnce?: boolean; /** What it says has the way back in a button: it needs no arrow. */ leads?: boolean; onClose: () => void; children: ReactNode }) {
  const close = useEffectEvent(onClose)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || document.querySelector('[role="dialog"],[role="alertdialog"],[data-radix-popper-content-wrapper]')) return
      // Escape belongs to the program that runs in a terminal, and closes a search field first.
      if ((e.target as HTMLElement | null)?.closest?.('[data-escape]')) return
      e.stopImmediatePropagation()
      close()
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [])
  const name = useId()
  const box = useRef<HTMLElement>(null)
  const [comes] = useState(!atOnce)
  // What had the keyboard: a field in here may take it before anything is on the screen.
  const [from] = useState(() => document.activeElement)
  useLayoutEffect(() => {
    const place = box.current?.offsetParent
    if (place instanceof HTMLElement) return cover(box.current!, place, from)
  }, [from])
  // The second half of a double click on what opened it is not meant for what lies there now.
  const came = useRef(0)
  useEffect(() => {
    came.current = performance.now()
  }, [])
  const early = (e: SyntheticEvent) => {
    if (e.timeStamp - came.current > DOUBLE_CLICK) return
    e.preventDefault()
    e.stopPropagation()
  }
  return (
    <section
      ref={box}
      data-closer
      tabIndex={-1}
      aria-labelledby={name}
      onPointerDownCapture={early}
      onMouseDownCapture={early}
      onClickCapture={early}
      className={cn('absolute inset-0 z-10 flex flex-col bg-bg outline-none', comes && 'animate-closer')}
    >
      {/* Without its arrow the title stands over what is under it. */}
      <header className="mx-auto mt-2 flex h-14 w-full shrink-0 items-center gap-2 px-3 max-sm:pl-5 sm:px-4 sm:max-lg:pl-15">
        {!leads && <BackArrow onBack={onClose} />}
        <h2 id={name} className="min-w-0 flex-1 truncate text-subtitle font-semibold">
          {title}
        </h2>
        {aside}
      </header>
      <div className="min-h-0 flex-1">{children}</div>
    </section>
  )
}

/**
 * What lies under it is deaf while it is there, and has the focus again after. It leaves the way it came:
 * a picture of it steps back, over the page that is there already.
 */
function cover(el: HTMLElement, place: HTMLElement, before: Element | null) {
  if (!el.contains(document.activeElement)) el.focus({ preventScroll: true })
  // Everything that stands before it in its place; also what comes there only now, as a list that was still read.
  const deaf = new Set<HTMLElement>()
  const hush = () => {
    for (let at = el; at !== place && at.parentElement; at = at.parentElement) {
      for (let other = at.previousElementSibling; other; other = other.previousElementSibling) {
        if (!(other instanceof HTMLElement) || other.inert || other.matches('[role=dialog]')) continue
        other.inert = true
        deaf.add(other)
      }
    }
  }
  hush()
  const comes = new MutationObserver(hush)
  comes.observe(place, { childList: true })
  return () => {
    comes.disconnect()
    deaf.forEach((other) => (other.inert = false))
    const at = document.activeElement
    if (before instanceof HTMLElement && (!at || at === document.body || el.contains(at))) giveFocusBack(before)
    if (!still()) stepBack(el, place)
  }
}

function stepBack(el: HTMLElement, place: HTMLElement) {
  const picture = el.cloneNode(true) as HTMLElement
  picture.inert = true
  picture.ariaHidden = 'true'
  picture.classList.remove('animate-closer')
  picture.classList.add('pointer-events-none')
  place.append(picture)
  // A copy begins at its top; this one stays where it was read.
  const parts = picture.querySelectorAll('*')
  el.querySelectorAll('*').forEach((part, i) => {
    if (part.scrollTop || part.scrollLeft) parts[i].scrollTo(part.scrollLeft, part.scrollTop)
  })
  const leave = picture.animate({ opacity: 0, transform: 'scale(0.985)' }, { duration: 200, easing: 'cubic-bezier(0.4, 0, 1, 1)', fill: 'forwards' })
  leave.onfinish = leave.oncancel = () => picture.remove()
}
