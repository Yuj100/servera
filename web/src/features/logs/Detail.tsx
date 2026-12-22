import { ChevronLeft, Copy, Filter, FilterX, X } from 'lucide-react'
import { useEffect, useId, type ReactNode } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import { copyText } from '@/lib/clipboard'
import { clockTime } from '@/lib/format'
import { overlayOpen } from '@/lib/platform'
import { useMediaQuery } from '@/lib/mediaQuery'
import { Joints } from '../database/Joints'
import { useBackToList } from './backToList'
import type { Line } from './line'

/**
 * All of one line, beside the list it stands in. Where there is no room for both it takes the place
 * of the list, with a way back. Escape closes it.
 */
export function Detail({ label, title, actions, onClose, children }: { label: string; title: string; actions?: ReactNode; onClose: () => void; children: ReactNode }) {
  const beside = useMediaQuery('(min-width: 64rem)')
  const id = useId()
  const box = useBackToList()
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || overlayOpen() || (e.target as HTMLElement | null)?.closest?.('input,textarea')) return
      // Before the page hears it, which would leave the service.
      e.stopImmediatePropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, { capture: true })
    return () => window.removeEventListener('keydown', onKey, { capture: true })
  }, [onClose])
  return (
    <aside ref={box} aria-label={label} className={cn('flex flex-col overflow-hidden', beside ? 'pane mr-4 mb-4 w-[clamp(380px,34vw,560px)] shrink-0 animate-fade-in' : 'absolute inset-0 z-10 bg-bg animate-closer')}>
      <header className={cn('flex h-14 shrink-0 items-center gap-1', beside ? 'pr-3 pl-5' : 'px-3')}>
        {!beside && (
          <IconButton label="Back" tooltip={false} onClick={onClose}>
            <ChevronLeft className="size-5" />
          </IconButton>
        )}
        <h2 className="min-w-0 flex-1 truncate text-body font-semibold tabular-nums">{title}</h2>
        {actions}
        {beside && (
          <IconButton label="Close" tooltip={false} onClick={onClose}>
            <X className="size-[18px]" />
          </IconButton>
        )}
      </header>
      {/* Named, so that the router does not scroll this line to where the one before it was read. */}
      <div data-scroll-restoration-id={id} className={cn('min-h-0 flex-1 overflow-y-auto overscroll-contain', beside ? 'px-5 pb-6' : 'px-5 pb-(--foot)')}>{children}</div>
    </aside>
  )
}

/** What was written, in full. */
export function Message({ children }: { children: ReactNode }) {
  return <p className="font-mono text-caption leading-5 break-words whitespace-pre-wrap [tab-size:4]">{children}</p>
}

/** Things known about the line, one a row. */
export function Facts({ children }: { children: ReactNode }) {
  return <div className="mt-5 flex flex-col first:mt-0">{children}</div>
}

/** Pressing it offers what can be done with it: copy it, or look for others that have the same. */
export function FactRow({ name, value, mono = false, filter, onFilter, more }: { name: string; value: string; mono?: boolean; /** The search that finds others like it; a - before it leaves them out. */ filter?: string; onFilter?: (filter: string) => void; more?: ReactNode }) {
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <button
          type="button"
          className="-mx-2.5 grid grid-cols-[minmax(96px,32%)_minmax(0,1fr)] gap-x-3 rounded-xs px-2.5 py-1 text-left text-caption leading-5 transition-colors hover:bg-surface-2 data-[state=open]:bg-surface-2"
        >
          <span className={cn('min-w-0 break-words text-fg-muted', mono && 'font-mono')}>
            <Joints text={name} at={/(?<=[._-])/} />
          </span>
          <span className={cn('min-w-0 break-words whitespace-pre-wrap', mono && 'font-mono')}>{value}</span>
        </button>
      </MenuTrigger>
      <MenuContent align="start">
        {more}
        {filter && onFilter && (
          <>
            <MenuItem icon={<Filter />} onSelect={() => onFilter(filter)}>Show Only These</MenuItem>
            <MenuItem icon={<FilterX />} onSelect={() => onFilter(`-${filter}`)}>Leave These Out</MenuItem>
          </>
        )}
        <MenuItem icon={<Copy />} onSelect={() => void copyText(value, name)}>Copy</MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}

/** The lines of the same time, short: each leads to its own detail. */
export function Around({ title, action, lines, current, onOpen }: { title: string; action?: ReactNode; lines: Line[]; current?: string; onOpen: (key: string) => void }) {
  return (
    <section className="mt-7">
      <header className="mb-1.5 flex min-h-8 items-center justify-between gap-3">
        <h3 className="text-body font-semibold">{title}</h3>
        {action}
      </header>
      {lines.map((l) => (
        <button
          key={l.key}
          type="button"
          aria-current={l.key === current || undefined}
          onClick={() => onOpen(l.key)}
          className={cn(
            'relative -mx-2.5 grid w-[calc(100%+20px)] grid-cols-[8ch_minmax(0,1fr)] gap-x-3 rounded-xs px-2.5 py-0.5 text-left font-mono text-caption leading-5 transition-colors hover:bg-surface-2',
            l.key === current ? 'bg-surface-2' : 'text-fg-muted',
          )}
        >
          {l.error && <span aria-label="Error" className="absolute inset-y-0.5 left-0 w-[3px] bg-danger" />}
          <span className="text-fg-subtle tabular-nums">{clockTime(l.ts)}</span>
          <span className="truncate">
            {l.text}
            {l.fields && <span className="text-fg-subtle">{l.fields.map(([k, v]) => `  ${k}=${v}`)}</span>}
          </span>
        </button>
      ))}
    </section>
  )
}
