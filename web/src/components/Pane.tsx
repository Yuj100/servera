import type { ReactNode } from 'react'
import { InfoTip } from '@/components/ui/InfoTip'
import { cn } from '@/lib/cn'

/**
 * A page's or a pane's title, with the way back when it is a page under another, and its action
 * beside it. Settings and Servers open this way, so they read as one system (experience.md,
 * "Settings").
 */
export function PageHeader({
  title,
  summary,
  action,
  back,
  level = 1,
  className,
}: {
  title: ReactNode
  /** Only for what the title cannot say; most pages need none. */
  summary?: ReactNode
  action?: ReactNode
  /** The page this one is under: "You" for API Tokens. */
  back?: ReactNode
  /** 2 under a page that has its own h1 (a settings pane under Settings). */
  level?: 1 | 2
  className?: string
}) {
  const H = level === 1 ? 'h1' : 'h2'
  return (
    <header className={cn('mb-6 flex flex-wrap items-center gap-x-6 gap-y-3 sm:mb-8', className)}>
      <div className="min-w-0 flex-1">
        {back}
        <H className="text-heading leading-tight font-semibold tracking-[-0.015em]">{title}</H>
        {summary && <p className="mt-1.5 text-body text-fg-muted">{summary}</p>}
      </div>
      {action && <div className="flex shrink-0 flex-wrap items-center gap-2">{action}</div>}
    </header>
  )
}

/** The way back to the page this one is under, above its title. */
export const backLink =
  '-ml-1 mb-1.5 inline-flex h-7 items-center gap-1 rounded-lg pr-2 text-body text-fg-muted transition-colors hover:text-fg [&>svg]:size-4'

export type Tone = 'success' | 'warning' | 'danger' | 'neutral' | 'change'

const dot: Record<Tone, string> = {
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  neutral: 'bg-fg-subtle',
  change: 'bg-change',
}

/**
 * A settings pane's first line: where things stand, as a dot and a sentence, a line of detail, and
 * the one action that fits (Backups, Notifications, Updates and the rest open this way).
 */
export function StatusLine({ tone, line, detail, action }: { tone: Tone; line: ReactNode; detail?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-3 sm:flex-row sm:gap-4">
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2.5 text-subtitle font-semibold tracking-[-0.01em]">
          <span aria-hidden className={cn('size-2.5 shrink-0 rounded-full', dot[tone])} />
          <span className="flex min-w-0 items-baseline gap-2">{line}</span>
        </p>
        {detail && <p className="mt-1.5 pl-5 text-body text-fg-muted">{detail}</p>}
      </div>
      {action && <div className="flex shrink-0 flex-wrap items-center gap-2 pl-5 sm:pl-0">{action}</div>}
    </div>
  )
}

/**
 * A titled part of a pane: its title (with a count and an (i) for what it is) over a hairline, an
 * action on the right; what follows are rows divided by hairlines, never a card. Every pane is
 * made of these, so the settings read as one system.
 */
export function Section({
  title,
  count,
  info,
  action,
  children,
}: {
  title: string
  count?: number
  info?: ReactNode
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="flex flex-col">
      <header className="flex min-h-10 flex-wrap items-center gap-1.5 border-b border-border pb-2.5">
        <h3 className="text-subtitle font-semibold tracking-[-0.01em]">
          {title}
          {count != null && <span className="ml-2 font-normal text-fg-subtle tabular-nums">{count}</span>}
        </h3>
        {info && <InfoTip>{info}</InfoTip>}
        {action && <div className="ml-auto flex items-center gap-2">{action}</div>}
      </header>
      <div className="flex flex-col gap-3 pt-3">{children}</div>
    </section>
  )
}

/** The small dot that says a row's state beside its words. */
export function Dot({ tone, className }: { tone: Tone; className?: string }) {
  return <span aria-hidden className={cn('size-2 shrink-0 rounded-full', dot[tone], className)} />
}

/**
 * A person: their picture, filling the circle edge to edge (ADR 0084), or their initials on a
 * quiet circle when they have none. The size comes from the className, the same for both.
 */
export function Initials({ name, src, className }: { name: string; src?: string; className?: string }) {
  if (src) {
    return <img src={src} alt="" draggable={false} className={cn('size-9 shrink-0 rounded-full bg-surface-3 object-cover', className)} />
  }
  // An email address gives its first letter only; a name its first two words' initials.
  const parts = name.includes('@') ? [name.trim()] : name.trim().split(/[\s._-]+/).filter(Boolean)
  const text = ((parts[0]?.[0] ?? '?') + (parts.length > 1 ? parts[1][0] : '')).toUpperCase()
  return (
    <span aria-hidden className={cn('flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-3 text-caption font-semibold text-fg-muted', className)}>
      {text}
    </span>
  )
}

/** A list's rows, divided by hairlines across the pane: what tells one row from the next. */
export const listClass = '-mx-3 flex flex-col [&>*+*]:border-t [&>*+*]:border-border'

/** A row of a list: full width, a soft background on hover, no corners of its own. */
export const rowClass = 'flex items-center gap-4 px-3 py-3 transition-colors'

/** A list as a block of rows divided by hairlines (the rows bring their own padding). */
export function Group({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn(listClass, className)}>{children}</div>
}

/**
 * One setting: what it is on the left (a title, and a line on what it does), its control on the
 * right; settings are divided by hairlines across the page, as the pane's header is.
 */
export function SettingRow({
  title,
  description,
  children,
  lead,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  children?: ReactNode
  /** Something that identifies the setting before its title, as a logo does. */
  lead?: ReactNode
  className?: string
}) {
  return (
    // On a phone the control goes under what it sets, full width when it is a field (ADR 0049).
    <div className={cn('flex flex-wrap items-center gap-x-6 gap-y-3 border-b border-border py-4 last:border-b-0 sm:flex-nowrap sm:py-5', className)}>
      {lead}
      <div className="min-w-0 flex-1 basis-48">
        <p className="text-lead font-medium">{title}</p>
        {description && <p className="mt-1 text-body text-fg-muted">{description}</p>}
      </div>
      {children && <div className="flex max-w-full shrink-0 flex-wrap items-center gap-3 max-sm:w-full max-sm:[&>input]:w-full">{children}</div>}
    </div>
  )
}

/** What a row that leads to a page of its own looks like: its name, what is there now, a chevron. */
export const linkRowClass =
  '-mx-3 flex min-h-14 items-center gap-4 rounded-control px-3 py-3 transition-colors hover:bg-surface-2/60 [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-fg-subtle'

/** Settings under a heading of their own, below the pane's first ones. */
export function SettingGroup({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col">
      {title && <h3 className="border-b border-border pb-2.5 text-subtitle font-semibold tracking-[-0.01em]">{title}</h3>}
      {children}
    </section>
  )
}

/** The last row of a long list: how many more there are, and the way to see them (or fewer). */
export function MoreRow({ hidden, open, onToggle, label }: { hidden: number; open: boolean; onToggle: () => void; label?: string }) {
  return (
    <li>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2.5 text-left text-caption font-medium text-fg-muted transition-colors hover:bg-surface-2/60 hover:text-fg"
      >
        {open ? 'Show Fewer' : `Show ${hidden} More${label ? ` ${label}` : ''}`}
      </button>
    </li>
  )
}
