import { ArrowUpRight } from 'lucide-react'
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type RefObject } from 'react'
import { Skeleton } from '@/components/ui/Skeleton'
import { Spinner } from '@/components/ui/Spinner'
import { cn } from '@/lib/cn'
import { rowId, type Item } from './steps'

/** Rows drawn at first, and with every screen scrolled: an account can have hundreds of repositories. */
const PAGE = 60

/**
 * What the field leads to: one list, steered from the field, the row in view lit. It keeps its height
 * whatever is in it, and fades where it goes on below.
 */
export function Rows({
  id,
  label,
  items,
  waiting,
  active,
  lit,
  busy,
  failed,
  followRef,
  carded,
  onPoint,
  onChoose,
  className,
}: {
  id: string
  label: string
  items: Item[]
  /** More is on its way. */
  waiting?: boolean
  active?: string
  /** Whether the row in view shows it: not on a touch screen, before anything is typed. */
  lit: boolean
  /** The row that works. */
  busy?: string
  failed?: { id: string; text: string }
  /** Set by the keys: the list then goes where they went, and never follows the pointer. */
  followRef: RefObject<boolean>
  /** Beside the list a card says what the row in view is. */
  carded: boolean
  onPoint: (id: string) => void
  onChoose: (item: Item) => void
  className?: string
}) {
  const list = useRef<HTMLDivElement>(null)
  const [pages, setPages] = useState(1)
  const [more, setMore] = useState(false)
  const at = items.findIndex((i) => i.id === active)
  const drawn = Math.max(pages * PAGE, at + 12)
  // Rows that pass under a pointer at rest are not pointed at.
  const pointer = useRef({ x: -1, y: -1 })

  const measure = () => {
    const el = list.current
    if (el) setMore(el.scrollTop + el.clientHeight < el.scrollHeight - 4)
  }
  useLayoutEffect(measure, [items])
  useEffect(() => {
    if (!followRef.current) return
    followRef.current = false
    // The first row's heading, and the space above it, come with it.
    if (at === 0) list.current?.scrollTo({ top: 0 })
    else list.current?.querySelector('[data-lit]')?.scrollIntoView({ block: 'nearest' })
  })

  const point = (item: Item) => (e: PointerEvent) => {
    const { x, y } = pointer.current
    pointer.current = { x: e.clientX, y: e.clientY }
    if (e.pointerType === 'mouse' && x >= 0 && (x !== e.clientX || y !== e.clientY) && item.id !== active) onPoint(item.id)
  }

  return (
    <div
      ref={list}
      id={id}
      role="listbox"
      aria-label={label}
      aria-busy={!!busy}
      // The focus stays in the field.
      onMouseDown={(e) => e.preventDefault()}
      onScroll={(e) => {
        measure()
        const el = e.currentTarget
        if (drawn < items.length && el.scrollTop + el.clientHeight * 2 > el.scrollHeight) setPages((n) => n + 1)
      }}
      className={cn('h-full scroll-py-2 overflow-y-auto overscroll-contain px-2 pb-2', more && '[mask-image:linear-gradient(to_bottom,black_calc(100%-40px),transparent)]', className)}
    >
      {items.slice(0, drawn).map((item) => (
        <Row
          key={item.id}
          id={rowId(id, item.id)}
          item={item}
          lit={lit && item.id === active}
          selected={item.id === active}
          busy={item.id === busy}
          carded={carded}
          problem={failed?.id === item.id ? failed.text : item.problem}
          onPointerMove={point(item)}
          onChoose={() => onChoose(item)}
        />
      ))}
      {waiting && <WaitingRows />}
    </div>
  )
}

/** What came under the pointer less than this ago was not aimed at. */
const UNSEEN = 300

/** A path breaks after its slashes before it breaks inside a name. */
const path = (text: string) => text.split(/(?<=\/)/).map((part, i) => <Fragment key={i}>{i > 0 && <wbr />}{part}</Fragment>)

function Row({
  id,
  item,
  lit,
  selected,
  busy,
  carded,
  problem,
  onPointerMove,
  onChoose,
}: {
  id: string
  item: Item
  lit: boolean
  selected: boolean
  busy: boolean
  carded: boolean
  problem?: string
  onPointerMove: (e: PointerEvent) => void
  onChoose: () => void
}) {
  const { mark, verb, of, name, hint, about, heading, href, end = href && <ArrowUpRight aria-label="Opens in a new tab" className="size-4" /> } = item
  const came = useRef(0)
  useEffect(() => {
    came.current = performance.now()
  }, [])
  return (
    <>
      {heading && <div className="flex h-10 items-end px-2.5 pb-1.5 text-caption text-fg-subtle first:h-8">{heading}</div>}
      <div
        id={id}
        role="option"
        aria-selected={selected}
        aria-description={carded ? about : undefined}
        data-lit={selected || undefined}
        onPointerMove={onPointerMove}
        // The second half of a double click is not a press on what came in its place.
        onClick={(e) => e.detail < 2 && e.timeStamp - came.current > UNSEEN && onChoose()}
        className={cn('flex min-h-11 cursor-default items-center gap-3 rounded-menu px-2.5 py-1 text-lead select-none active:bg-surface-2', lit && 'bg-surface-2')}
      >
        <span aria-hidden className="flex size-6 shrink-0 items-center justify-center">
          {busy ? <Spinner className="size-[18px] text-fg-muted" /> : mark}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 items-baseline gap-x-2 max-sm:flex-wrap">
            <span className="max-w-full shrink-0 wrap-anywhere">
              {verb && <span className="text-fg-muted">{verb} </span>}
              {of && <span className="text-fg-muted">{path(of)}</span>}
              {path(name)}
            </span>
            {hint && <span className="min-w-0 truncate text-body text-fg-subtle">{hint}</span>}
            {about && <span className={cn('min-w-0 truncate text-body text-fg-subtle max-sm:w-full max-sm:text-caption', carded && 'sm:hidden')}>{about}</span>}
          </span>
          {problem && (
            <span role="alert" className="block pb-1 text-body leading-snug text-danger">
              {problem}
            </span>
          )}
        </span>
        {end && <span className="shrink-0 text-body text-fg-subtle">{end}</span>}
      </div>
    </>
  )
}

const WIDTHS = ['w-40', 'w-56', 'w-32', 'w-48', 'w-44']

/** The shapes of rows, once waiting has lasted long enough to be noticed. */
function WaitingRows() {
  return (
    <div role="status" aria-label="Loading" className="animate-appear">
      {Array.from({ length: 7 }, (_, i) => (
        <div key={i} className="flex h-11 items-center gap-3 px-2.5">
          <Skeleton className="mx-0.5 size-5 rounded-full" />
          <Skeleton className={cn('h-3', WIDTHS[i % WIDTHS.length])} />
        </div>
      ))}
    </div>
  )
}
