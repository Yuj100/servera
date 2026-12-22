import { ChevronRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { chooseByArrow, tabStop } from '@/lib/arrows'
import { cn } from '@/lib/cn'
import { CheckboxMark, RadioMark } from './Checkbox'
import { Spinner } from './Spinner'

/** Which of several things to add: one list on the dialog's own surface, each a line that leads on. */
export function PickList({ label, heading, children }: { label: string; /** Shows the label over the list, where a dialog has two of them. */ heading?: boolean; children: ReactNode }) {
  return (
    <section>
      {heading && (
        <h3 aria-hidden className="mb-1 text-caption font-medium text-fg-subtle">
          {label}
        </h3>
      )}
      <ul aria-label={label} className="-mx-3 flex flex-col">
        {children}
      </ul>
    </section>
  )
}

/** The same list where one line is chosen: a long one scrolls by itself, so what follows it stays near. */
export function OptionList({
  label,
  value,
  onChange,
  options,
}: {
  label: string
  value?: string
  onChange: (value: string) => void
  options: ReadonlyArray<{ value: string; title: string; /** In grey at the end: what it is. */ kind?: string }>
}) {
  const values = options.map((o) => o.value)
  return (
    <div role="radiogroup" aria-label={label} onKeyDown={chooseByArrow} className="-mx-3 flex max-h-[284px] flex-col overflow-y-auto">
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={o.value === value} tabIndex={tabStop(values, value, o.value)} onClick={() => onChange(o.value)} className={cn(line, 'shrink-0 focus-visible:-outline-offset-2')}>
          <RadioMark checked={o.value === value} />
          <span className="min-w-0 flex-1 truncate text-body font-medium">{o.title}</span>
          {o.kind && <span className="shrink-0 text-body text-fg-muted">{o.kind}</span>}
        </button>
      ))}
    </div>
  )
}

const line = 'flex min-h-11 w-full items-center gap-3.5 rounded-control px-3 py-2 text-left transition-colors hover:bg-surface-2 disabled:pointer-events-none'

export function Pick({ mark, title, note, onPress, disabled, loading }: { mark?: ReactNode; title: string; note?: ReactNode; onPress: () => void; disabled?: boolean; loading?: boolean }) {
  return (
    <li>
      <button type="button" disabled={disabled || loading} aria-busy={loading || undefined} onClick={onPress} className={cn(line, !loading && 'disabled:opacity-50')}>
        {mark && <span className="flex size-5 shrink-0 items-center justify-center">{mark}</span>}
        <span className="min-w-0 flex-1">
          <span className="block truncate text-body font-medium">{title}</span>
          {note && <span className="mt-0.5 block text-caption break-words text-fg-muted">{note}</span>}
        </span>
        {loading ? <Spinner className="size-4 shrink-0" /> : <ChevronRight className="size-4 shrink-0 text-fg-subtle" aria-hidden />}
      </button>
    </li>
  )
}

/** The same line where several may be chosen: a tick at its start instead of a way on. */
export function Tick({
  on,
  mark,
  title,
  value,
  note,
  onChange,
  disabled,
}: {
  on: boolean
  mark?: ReactNode
  title: string
  /** In grey at the end: where it is, what it is. */
  value?: ReactNode
  note?: ReactNode
  onChange: (on: boolean) => void
  disabled?: boolean
}) {
  return (
    <li>
      <button type="button" role="checkbox" aria-checked={on} disabled={disabled} onClick={() => onChange(!on)} className={cn(line, 'disabled:opacity-50')}>
        <CheckboxMark checked={on} />
        {mark && <span className="flex size-5 shrink-0 items-center justify-center">{mark}</span>}
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-baseline gap-x-4">
            <span className="min-w-0 grow text-body font-medium break-words">{title}</span>
            {value && <span className="min-w-0 text-body break-words text-fg-muted">{value}</span>}
          </span>
          {note && <span className="mt-0.5 block text-caption break-words text-fg-muted">{note}</span>}
        </span>
      </button>
    </li>
  )
}
