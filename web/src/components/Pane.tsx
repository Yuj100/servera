import { Link, type LinkProps } from '@tanstack/react-router'
import { ChevronDown, ChevronRight, Ellipsis } from 'lucide-react'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { BackArrow } from '@/components/ui/BackArrow'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { LeaveIcon } from '@/components/ui/acts'
import { useCurrentShown } from '@/components/ui/useCurrentShown'
import { cn } from '@/lib/cn'
import { initialsOf } from '@/lib/initials'
import { toneBg } from '@/lib/status'

/*
 * What pages are built from (experience.md, "Settings"): a page is groups, a group is one grey pane
 * of rows, a row is one line. Nothing else has a box.
 */

/** One pane of rows. A title only where a page has two groups to tell apart; an action belongs to the group. */
export function Group({ title, action, children, className }: { title?: ReactNode; action?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={className}>
      {(title || action) && (
        <header className="mb-2.5 flex min-h-8 items-center justify-between gap-3 px-1">
          {title && <h2 className="text-subtitle font-semibold tracking-[-0.01em]">{title}</h2>}
          {action}
        </header>
      )}
      <div className="pane divide-y divide-border overflow-hidden">{children}</div>
    </section>
  )
}

/** Groups below each other, with the space that tells them apart. */
export function Groups({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn('flex flex-col gap-10', className)}>{children}</div>
}

// With a small button or ⋯ in it, and its hairline, a row is 52 px too.
const row = 'flex min-h-[52px] w-full items-center gap-4 px-5 py-[9.5px] text-left'
// The pane cuts off what stands out of it, so the ring of its rows is drawn inside, round as its corners.
const pressable =
  'transition-colors hover:bg-surface-2/70 focus-visible:rounded-card focus-visible:-outline-offset-3 [&>:focus-visible]:rounded-card [&>:focus-visible]:-outline-offset-3'

/**
 * One line of a pane: what it is, and at its end its control, its value or its menu. A second line is
 * for a problem, or for what tells two rows apart, never for an explanation.
 *
 * With `to` or `onPress` the whole row leads somewhere, and a chevron says so; with `open` it folds
 * out what stands under it instead.
 */
export function Row({
  lead,
  title,
  note,
  tone,
  value,
  menu,
  menuLabel,
  children,
  to,
  href,
  onPress,
  open,
  whole,
  className,
}: {
  /** What identifies it before it is read: a logo, a dot, a person. */
  lead?: ReactNode
  title: ReactNode
  note?: ReactNode
  /** A note that says what is wrong wears its colour. */
  tone?: 'danger' | 'warning' | 'change'
  /** What it is set to or when it was, in grey at the end. */
  value?: ReactNode
  /** Everything else that can be done with it: MenuItems, behind ⋯. */
  menu?: ReactNode
  menuLabel?: string
  /** Its control: a switch, a field, a button. On a phone a wide one goes under the title. */
  children?: ReactNode
  to?: LinkProps
  /** It leads out of the dashboard: opened beside it, and marked as such. */
  href?: string
  onPress?: () => void
  open?: boolean
  /** It is read to its end, as what is wrong is: nothing of its title is cut, and on a phone its button goes under the words, in line with them. */
  whole?: boolean
  className?: string
}) {
  const body = (
    <>
      {lead && <span className="flex shrink-0 items-center">{lead}</span>}
      {/* Both take what they need. Where there is not enough, the title keeps two parts and the value three (one that is `data-whole` is never cut); on a phone the value then stands under the title, which is what is read. */}
      <span className={cn('min-w-0 flex-1', whole && !!children && 'max-sm:basis-3/4', value != null && 'flex items-baseline justify-between gap-x-4 max-sm:flex-wrap sm:items-center')}>
        <span className={cn('min-w-0', value == null ? 'block' : 'max-w-max flex-2 max-sm:contents')}>
          <span className={cn('block max-w-full text-body font-medium', whole ? 'text-pretty [overflow-wrap:anywhere]' : 'truncate max-sm:line-clamp-2 max-sm:break-words max-sm:whitespace-normal')}>{title}</span>
          {note && (
            <span className={cn('mt-0.5 block text-caption text-pretty break-words max-sm:order-1 max-sm:basis-full', tone ? { danger: 'text-danger', warning: 'text-warning', change: 'text-change' }[tone] : 'text-fg-muted')}>
              {note}
            </span>
          )}
        </span>
        {value != null && <span className="max-w-full truncate text-body text-fg-muted tabular-nums empty:hidden sm:ml-auto sm:max-w-max sm:min-w-0 sm:flex-3 sm:has-data-whole:flex-none">{value}</span>}
      </span>
    </>
  )
  const more = menu && (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label={menuLabel ?? 'More'} tooltip={false} size="sm" className="-mr-2">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent align="end">{menu}</MenuContent>
    </MenuRoot>
  )
  const chevron = href ? (
    <LeaveIcon className="-mr-1 size-4 shrink-0 text-fg-subtle" aria-hidden />
  ) : open === undefined ? (
    <ChevronRight className="-mr-1 size-4 shrink-0 text-fg-subtle" aria-hidden />
  ) : (
    <ChevronDown className={cn('-mr-1 size-4 shrink-0 text-fg-subtle transition-transform duration-surface', open && 'rotate-180')} aria-hidden />
  )
  if (to || href || onPress) {
    // The menu is not inside the link: a row has one thing to press and one beside it.
    const press = cn('flex min-w-0 flex-1 items-center gap-4 py-2.5 pl-5', menu || children ? 'pr-4' : 'pr-5')
    return (
      <div className={cn('flex min-h-[52px] items-stretch', pressable, className)}>
        {to ? (
          <Link {...to} className={press}>
            {body}
            {!menu && chevron}
          </Link>
        ) : href ? (
          <a href={href} target="_blank" rel="noreferrer" className={press}>
            {body}
            {chevron}
          </a>
        ) : (
          // A double click is one press, also when the first half brought the row there.
          <button type="button" aria-expanded={open} onClick={(e) => e.detail < 2 && onPress?.()} className={cn(press, 'text-left')}>
            {body}
            {!menu && chevron}
          </button>
        )}
        {(children || more) && (
          <span className="flex shrink-0 items-center gap-4 pr-5">
            {children}
            {more}
          </span>
        )}
      </div>
    )
  }
  return (
    <div className={cn(row, 'pane-row max-sm:flex-wrap', whole && 'max-sm:[&>button]:ml-auto', className)}>
      {body}
      {children && <span className={cn('flex max-w-full shrink-0 items-center gap-2 max-sm:[&:has(input:not([type=checkbox]),select,textarea)]:w-full', whole && !!lead && 'max-sm:ml-6')}>{children}</span>}
      {more}
    </div>
  )
}

/**
 * A row that does something to the list it ends: "Add Variable", "Show 9 More". Its icon takes the
 * 20 px of the rows' own, so the words line up. At its `end` is what can be done with the whole list.
 */
export function ActionRow({
  id,
  icon,
  children,
  onPress,
  danger,
  disabled,
  end,
}: {
  id?: string
  icon?: ReactNode
  children: ReactNode
  onPress: () => void
  danger?: boolean
  disabled?: boolean
  end?: ReactNode
}) {
  const button = (
    <button
      id={id}
      type="button"
      onClick={onPress}
      disabled={disabled}
      className={cn(end ? 'flex min-w-0 flex-1 items-center gap-4 pl-5 text-left' : row, pressable, 'text-body font-medium disabled:opacity-50 [&>svg]:mx-px [&>svg]:size-[18px]', danger ? 'text-danger' : 'text-fg-muted hover:text-fg')}
    >
      {icon}
      {children}
    </button>
  )
  if (!end) return button
  return (
    <div className="relative flex min-h-[52px] items-stretch">
      {button}
      <span className="flex shrink-0 items-center pr-5">{end}</span>
    </div>
  )
}

/** The end of a list that is not shown whole: how many more there are, where that is known. */
export function ShowMore({ left, older, busy, onPress }: { left?: number; /** It goes back in time. */ older?: boolean; busy?: boolean; onPress: () => void }) {
  if (left !== undefined && left <= 0) return null
  return (
    <ActionRow icon={<ChevronDown />} onPress={onPress} disabled={busy}>
      {older ? 'Show Older' : left === undefined ? 'Show More' : `Show ${left} More`}
    </ActionRow>
  )
}

/** An ActionRow that asks which one first: "Add Address" opens a menu of the kinds there are. */
export function ActionMenu({ icon, children, menu }: { icon?: ReactNode; children: ReactNode; menu: ReactNode }) {
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <button type="button" className={cn(row, pressable, 'text-body font-medium text-fg-muted hover:text-fg data-[state=open]:bg-surface-2/70 data-[state=open]:text-fg [&>svg]:mx-px [&>svg]:size-[18px]')}>
          {icon}
          {children}
        </button>
      </MenuTrigger>
      <MenuContent align="start">{menu}</MenuContent>
    </MenuRoot>
  )
}

/** A pane with nothing in it yet: one line, and the first thing to do. */
export function EmptyRow({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className={cn(row, 'justify-between text-body text-fg-muted')}>
      <span className="min-w-0 flex-1">{children}</span>
      {action}
    </div>
  )
}

/**
 * Settings, at any distance: the words of its panes on the left, the chosen one beside them. On a
 * phone the words are a row above it.
 */
export function SettingsFrame({
  label,
  items,
  pane,
  children,
}: {
  label: string
  items: Array<{ id: string; label: ReactNode; to: LinkProps; current: boolean }>
  /** What is open: a new one starts at its top and appears in place of the old. */
  pane: string
  children: ReactNode
}) {
  const list = useRef<HTMLElement>(null)
  const page = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    page.current?.scrollTo(0, 0)
  }, [pane])
  // On a phone the list is a row, and the current word may be out of it.
  useCurrentShown(list)
  return (
    // After each navigation the router scrolls an element to where it was before, found by this name: a new
    // pane is another element to it, and the one that Back leads to is the same again.
    <div ref={page} data-scroll-restoration-id={pane} className="h-full scroll-pb-(--foot) overflow-y-auto overscroll-contain scrollbar-gutter-stable">
      <div className={cn('mx-auto flex w-full flex-col px-5 pb-(--foot) sm:px-8 md:flex-row md:gap-10 md:pt-10 lg:gap-14', items.length > 1 ? 'max-w-[976px] pt-2' : 'max-w-[744px] pt-6')}>
        {/* One word is nothing to choose from. */}
        {items.length > 1 && (
          <nav
            ref={list}
            data-scroll-restoration-id={`${pane}/words`}
            aria-label={label}
            className="relative -mx-5 mb-5 flex shrink-0 gap-0.5 overflow-x-auto px-3 max-md:fade-more [scrollbar-width:none] sm:-mx-8 sm:px-6 md:sticky md:top-10 md:mx-0 md:mb-0 md:w-44 md:flex-col md:self-start md:overflow-visible md:px-0"
          >
            {items.map((i) => (
              <Link
                key={i.id}
                {...i.to}
                activeOptions={{ exact: true }}
                aria-current={i.current ? 'page' : undefined}
                className={cn(
                  'flex h-9 shrink-0 items-center rounded-full px-3.5 text-body font-medium whitespace-nowrap transition-colors [@media(pointer:coarse)_and_(min-height:32rem)]:h-11',
                  i.current ? 'bg-surface-2 text-fg' : 'text-fg-muted hover:text-fg',
                )}
              >
                {i.label}
              </Link>
            ))}
          </nav>
        )}
        <div key={pane} className="min-w-0 flex-1">
          {children}
        </div>
      </div>
    </div>
  )
}

/** The way back from a page under a pane ("Agents and Tokens" under You), with its name. */
export function BackHeader({ title, to, action }: { title: ReactNode; to: LinkProps; action?: ReactNode }) {
  return (
    <header className="mb-5 flex min-h-9 items-center gap-1">
      <BackArrow to={to} className="-ml-2.5" />
      <h1 className="min-w-0 flex-1 truncate text-subtitle font-semibold tracking-[-0.01em]">{title}</h1>
      {action}
    </header>
  )
}

export type Tone = 'success' | 'warning' | 'danger' | 'neutral' | 'change'

/** The small dot that says how a row is. Give it a label where no word beside it says the same. */
export function Dot({ tone, label, className }: { tone: Tone; label?: string; className?: string }) {
  return <span role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true} title={label} className={cn('size-2 shrink-0 rounded-full', toneBg[tone], className)} />
}

/**
 * A person: their picture, filling the circle edge to edge (ADR 0084), or their initials on a
 * quiet circle when they have none. The size comes from the className, the same for both.
 */
export function Initials({ name, src, className }: { name: string; src?: string; className?: string }) {
  // cn only joins, so a second size next to the first would not win over it.
  const size = !/\bsize-/.test(className ?? '') && 'size-9'
  if (src) {
    return <img src={src} alt="" draggable={false} className={cn(size, 'shrink-0 rounded-full bg-surface-3 object-cover', className)} />
  }
  return (
    <span aria-hidden className={cn(size, 'flex shrink-0 items-center justify-center rounded-full bg-surface-3 text-caption font-semibold text-fg-muted', className)}>
      {initialsOf(name)}
    </span>
  )
}
