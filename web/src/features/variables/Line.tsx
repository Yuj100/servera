import { Fragment, useLayoutEffect, useRef, type AriaRole, type MouseEvent, type ReactNode } from 'react'
import { Code, Part } from '@/components/code/Code'
import { cn } from '@/lib/cn'
import { placed } from '@/lib/syntax'
import { show, unfold } from './rowElement'

/**
 * A line of a list of variables: a name, its value beside it (under it on a phone), and at the end
 * what can be done. Every kind of line stands on the same two columns.
 */
export function Line({
  id,
  name,
  value,
  end,
  note,
  fresh,
  tight = true,
  role = 'listitem',
  onPress,
}: {
  /** The variable it shows, to find its line by. */
  id?: string
  name: ReactNode
  value?: ReactNode
  end?: ReactNode
  /** What is wrong with it, and what mends it. */
  note?: ReactNode
  fresh?: boolean
  /** On a phone the value stands close under the name; a field keeps a step away from it. */
  tight?: boolean
  role?: AriaRole
  /** The whole line can be pressed, except what stands at its end and the buttons under it. */
  onPress?: () => void
}) {
  const line = useRef<HTMLDivElement>(null)
  const came = useRef(fresh)
  useLayoutEffect(() => {
    if (came.current && line.current) unfold(line.current)
    came.current = false
  }, [])
  const down = useRef([0, 0])
  // The second press of a double click was meant for what stood here before it: Add, which moves down a line.
  const second = (e: MouseEvent) => e.detail > 1
  const press = (e: MouseEvent<HTMLDivElement>) => {
    const at = e.target as Element
    // A press in the line's menu comes here too.
    if (second(e) || !e.currentTarget.contains(at) || at.closest('[data-end], button:not([data-value])')) return
    // So does the end of a selection. One that was there before says nothing about this press.
    const drawn = e.detail > 0 && Math.hypot(e.clientX - down.current[0], e.clientY - down.current[1]) > 4
    if (drawn && window.getSelection()?.toString()) return
    onPress?.()
  }
  return (
    <div
      ref={line}
      role={role}
      data-name={id}
      onPointerDown={(e) => (down.current = [e.clientX, e.clientY])}
      onMouseDown={(e) => onPress && second(e) && e.preventDefault()}
      onClick={onPress && press}
      className={cn('group min-h-[52px] scroll-mt-4 scroll-mb-(--foot)', onPress && 'cursor-default transition-colors hover:bg-surface-2/70', fresh && 'animate-row-fresh')}
    >
      {/* 52 px with the hairline under it, like every row. */}
      <div className="flex gap-x-5 px-5 pt-2 pb-[7px] max-sm:flex-wrap">
        <div className="min-w-0 max-sm:flex-1 sm:w-2/5 sm:shrink-0">{name}</div>
        {value && <div className={cn('relative min-w-0 flex-1 max-sm:order-last max-sm:basis-full', tight && 'max-sm:-mt-2.5', tight && !!end && 'max-sm:pr-9')}>{value}</div>}
        {end && (
          <div data-end className="ml-auto flex h-9 shrink-0 items-center gap-2">
            {end}
          </div>
        )}
      </div>
      {note}
    </div>
  )
}

/** The name in its column. */
export function NameText({ quiet, gone, children }: { quiet?: boolean; gone?: boolean; children: string }) {
  return (
    <span className={cn('block py-2 font-mono text-caption leading-5 break-words select-text', gone ? 'text-fg-subtle line-through' : quiet ? 'text-fg-muted' : 'font-medium')}>
      <Name>{children}</Name>
    </span>
  )
}

const parted = (text: string, at: RegExp) =>
  text.split(at).map((part, i) => (
    <span key={i}>
      {i > 0 && <wbr />}
      {part}
    </span>
  ))

/** A name in capitals and underscores, which may break after one. */
export const Name = ({ children }: { children: string }) => parted(children, /(?<=_)(?=[^_])/)

/** What a reference leads to, mostly an address: it breaks between its parts, and within one only where that is longer than a line. */
export function Followed({ children }: { children: string }) {
  if (children.length > 1000) return <Code lang="value">{children}</Code>
  return placed(children, 'value').map((t) => (
    <Fragment key={t.at}>
      {/^[^/@:?&=,]/.test(t.text) && /[/@:?&=,]$/.test(children.slice(0, t.at)) && <wbr />}
      <Part token={t}>{parted(t.text, /(?<=[/@:?&=,])(?=[^/@:?&=,])/)}</Part>
    </Fragment>
  ))
}

/**
 * A button at the end of a value that shows while the mouse rests on the line; until then the value has
 * the whole width. It lies over the first line of the value and within the ring the value has when it
 * is focused. A touch screen has it in the menu.
 */
export function OnHover({ children }: { children: ReactNode }) {
  return (
    <span
      className={cn(
        'pointer-events-none absolute top-0 right-1 flex h-9 items-center pl-4 opacity-0 transition-opacity *:pointer-events-auto *:relative',
        'before:absolute before:inset-x-0 before:top-1 before:h-6 before:rounded-control before:bg-pane before:[mask-image:linear-gradient(to_right,transparent,black_1rem)]',
        'group-hover:before:bg-linear-to-r group-hover:before:from-surface-2/70 group-hover:before:to-surface-2/70',
        'group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:hidden',
      )}
    >
      {children}
    </span>
  )
}

/** A line under a line: what is wrong with it, and the button that mends it. A refusal answers what was just done, so it comes into view. */
export function Note({ tone, children }: { tone: 'warning' | 'danger'; children: ReactNode }) {
  const note = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (tone === 'danger') show(note.current)
  }, [tone])
  return (
    <div
      ref={note}
      role="status"
      className={cn('-mt-1 flex scroll-mb-(--foot) flex-wrap items-center gap-x-3 gap-y-2 px-5 pb-3 text-caption', tone === 'danger' ? 'text-danger' : 'text-warning')}
    >
      {children}
    </div>
  )
}

/** A value where its field opens, so that the text of both stands at the same place. */
export const valueText = '-ml-3 block w-[calc(100%+12px)] px-3 py-2 font-mono text-caption leading-5'

/** One that can be pressed. Its ring keeps clear of the name above it on a phone. */
export const valueButton = 'rounded-control text-left focus-visible:-outline-offset-2 max-sm:focus-visible:-outline-offset-4'

/** A field as high as the line it opens in, its text exactly where the line's stood. */
export const nameField =
  '-ml-3 block h-9 w-[calc(100%+12px)] rounded-control bg-[var(--field)] px-3 font-mono text-caption font-medium text-fg outline-none placeholder:font-normal placeholder:text-fg-subtle ' +
  'transition-[background-color,box-shadow] focus:bg-bg focus:shadow-[inset_0_0_0_1.5px_var(--fg)] aria-[invalid=true]:shadow-[inset_0_0_0_1.5px_var(--danger)]'
