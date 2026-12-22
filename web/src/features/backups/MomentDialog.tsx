import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice, Choices } from '@/components/ui/Choice'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Input, Select } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import { clockTime, dayLabel, relativeTime } from '@/lib/format'
import { still } from '@/lib/motion'
import type { Backup } from '@/lib/types'
import { backupAt, backupMoment, clockOf, dayOf, daysIn, firstMoment, happenings, momentOf, momentOfLine, stepAt, timeline, wholeSeconds, type Happening, type Line } from './moments'
import type { Subject, useDeployed } from './useProtection'
import { inSentence, outlives, type Reach } from './words'

type Deployed = ReturnType<typeof useDeployed>

/** What is asked to be restored: the database, or one backup of it. */
export type Ask = Backup | 'any'

/**
 * Restore, for a database that can go back to any second: a moment is chosen, by its time or by what
 * happened around it, and becomes a new database. The moment of a backup can also go over this one.
 */
export function MomentDialog({ ask, onClose, subject, reach, list, deployed, onBeside, onOver }: { ask: Ask | null; onClose: () => void; subject: Subject; reach: Reach; list: readonly Backup[]; deployed: Deployed; onBeside: (iso: string) => void; onOver: (b: Backup) => void }) {
  const [last, setLast] = useState(ask)
  if (ask && ask !== last) setLast(ask)
  const a = ask ?? last
  return (
    <DialogRoot open={!!ask} onOpenChange={(o) => !o && onClose()}>
      <DialogContent size="lg" title={`Restore ${subject.name}`}>
        {reach.from && a && (
          <Picker
            key={a === 'any' ? a : a.id}
            first={a === 'any' ? null : backupMoment(a)}
            subject={subject}
            from={reach.from}
            to={reach.to}
            list={list}
            deployed={deployed}
            onCancel={onClose}
            onBeside={(iso) => {
              onClose()
              onBeside(iso)
            }}
            onOver={(b) => {
              onClose()
              onOver(b)
            }}
          />
        )}
      </DialogContent>
    </DialogRoot>
  )
}

/** Now, read again every few seconds: what is said beside it stays true while the dialog is open. */
function useClock() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 5000)
    return () => clearInterval(t)
  }, [])
  return now
}

function Picker({ first, subject, from, to, list, deployed, onCancel, onBeside, onOver }: { first: number | null; subject: Subject; from: string; to?: string; list: readonly Backup[]; deployed: Deployed; onCancel: () => void; onBeside: (iso: string) => void; onOver: (b: Backup) => void }) {
  const now = useClock()
  const span = useMemo(() => wholeSeconds(from, to ? Date.parse(to) : now), [from, to, now])
  const around = useMemo(() => happenings(deployed.services, list, span), [deployed.services, list, span])
  // Until one is chosen, it is the one before the last change, as soon as that is known.
  const [opened] = useState(span)
  const [chosen, setMoment] = useState<number | null>(first)
  const moment = chosen ?? firstMoment(around, opened)
  // What stands in the field while it is written, and is not a moment's own time yet.
  const [typed, setTyped] = useState<string | null>(null)
  const day = dayOf(moment)
  const { lines, after } = useMemo(() => timeline(around, span, deployed.since, moment, now, !!to), [around, span, deployed.since, moment, now, to])

  const clamp = (t: number) => Math.min(span.to, Math.max(span.from, t))
  const choose = (t: number) => {
    setTyped(null)
    setMoment(clamp(t))
  }
  const wrong =
    typed !== null && momentOf(day, typed) === null
      ? 'Write a time like 14:02 or 14:02:11'
      : moment < span.from
        ? `The first moment is ${inSentence(new Date(span.from).toISOString(), now, { seconds: true })}`
        : moment > span.to
          ? to
            ? `The last moment is ${inSentence(new Date(span.to).toISOString(), now, { seconds: true })}`
            : 'This is still to come'
          : null
  const backup = backupAt(list, moment)
  const [wanted, setWanted] = useState(false)
  const over = wanted && subject.running ? backup : undefined

  // An arrow key changes the part of the time the caret stands in, and leaves it there.
  const field = useRef<HTMLInputElement>(null)
  const caret = useRef<[number, number] | null>(null)
  useLayoutEffect(() => {
    if (caret.current) field.current?.setSelectionRange(...caret.current)
    caret.current = null
  })
  const step = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return
    e.preventDefault()
    const at = e.currentTarget.selectionStart ?? 0
    const start = at <= 2 ? 0 : at <= 5 ? 3 : 6
    caret.current = [start, start + 2]
    choose(moment + (e.key === 'ArrowUp' ? 1 : -1) * stepAt(at))
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (wrong) return
        if (over) onOver(over)
        else onBeside(new Date(moment).toISOString())
      }}
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex gap-2">
          <Input
            ref={field}
            aria-label="Time"
            aria-invalid={!!wrong}
            aria-describedby="moment-says"
            autoComplete="off"
            spellCheck={false}
            className="w-[6.5rem] tabular-nums"
            value={typed ?? clockOf(moment)}
            onKeyDown={step}
            onChange={(e) => {
              setTyped(e.target.value)
              const t = momentOf(day, e.target.value)
              if (t !== null) setMoment(t)
            }}
            onBlur={() => !wrong && setTyped(null)}
          />
          <Select aria-label="Day" className="w-auto" value={day} onChange={(e) => choose(momentOf(e.target.value, clockOf(moment)) ?? moment)}>
            {daysIn(span).map((d) => (
              <option key={d} value={d}>
                {dayLabel(`${d}T12:00:00`, now)}
              </option>
            ))}
          </Select>
        </div>
        <p id="moment-says" aria-live="polite" className={cn('text-body max-sm:basis-full', wrong ? 'text-danger' : 'text-fg-muted')}>
          {wrong ?? relativeTime(new Date(moment).toISOString(), now)}
        </p>
      </div>
      {deployed.loading ? <Loading /> : <Timeline lines={lines} after={after} moment={moment} onChoose={choose} />}
      <Choices label="Where to" className="mt-4 flex flex-col gap-2">
        <Choice on={!over} onSelect={() => setWanted(false)} title="Into a new database" text={`${subject.name} itself is not changed.`} />
        <Choice on={!!over} onSelect={() => setWanted(true)} disabled={!backup || !subject.running} title={`Over ${subject.name}`} text={!subject.running ? 'Only while it runs.' : backup ? outlives(subject.service) : 'Only from a backup.'} />
      </Choices>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant={over ? 'danger' : 'primary'} disabled={!!wrong}>
          Restore
        </Button>
      </DialogFooter>
    </form>
  )
}

const LINE = 40
/** The place of the chosen moment among the lines: they part for it. */
const CUT = 36
const PAD = 16

/**
 * What happened to the database, newest first, parted at the chosen moment. What stands above it came
 * later, and is not in what is restored.
 */
function Timeline({ lines, after, moment, onChoose }: { lines: Line[]; after: number; moment: number; onChoose: (t: number) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const y = PAD + after * LINE
  const settled = useRef(false)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    if (y < el.scrollTop + LINE || y + CUT > el.scrollTop + el.clientHeight - LINE) {
      el.scrollTo({ top: y + CUT / 2 - el.clientHeight / 2, behavior: settled.current && !still() ? 'smooth' : 'instant' })
    }
    settled.current = true
  }, [y])

  const moments = lines.map(momentOfLine)
  const chosen = moments.indexOf(moment)
  const onKeyDown = (e: KeyboardEvent) => {
    const older = moments.findIndex((t) => t !== null && t < moment)
    const newer = moments.findLastIndex((t) => t !== null && t > moment)
    const to = { ArrowDown: older, ArrowUp: newer, Home: moments.findIndex((t) => t !== null), End: moments.length - 1 }[e.key]
    if (to === undefined) return
    e.preventDefault()
    if (to >= 0) onChoose(moments[to]!)
  }

  return (
    <Well>
      <div
        ref={box}
        role="listbox"
        aria-label="What happened, newest first"
        aria-activedescendant={chosen >= 0 ? `moment-${chosen}` : undefined}
        tabIndex={0}
        onKeyDown={onKeyDown}
        className="relative h-full overflow-y-auto overscroll-contain px-5 outline-none [mask-image:linear-gradient(transparent,black_16px,black_calc(100%-32px),transparent)] sm:px-6"
      >
        <div className="relative" style={{ height: 2 * PAD + CUT + lines.length * LINE, paddingTop: PAD }}>
          {lines.map((l, i) => (
            <Told key={idOf(l)} line={l} id={`moment-${i}`} on={i === chosen} lost={i < after} opens={opens(lines[i - 1])} closes={closes(lines[i + 1])} onChoose={onChoose} />
          ))}
          <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 flex h-9 items-center transition-transform duration-panel ease-out-soft" style={{ transform: `translateY(${y}px)` }}>
            <span className="-ml-2 flex h-6 shrink-0 items-center rounded-full bg-accent px-2 text-caption font-semibold text-accent-fg tabular-nums">{clockOf(moment)}</span>
            <span className="h-0.5 flex-1 rounded-r-full bg-accent" />
          </div>
        </div>
      </div>
    </Well>
  )
}

/** The window the lines are seen through, from edge to edge of the dialog. */
const Well = ({ children }: { children: ReactNode }) => (
  <div className="-mx-5 mt-3 -mb-1 h-64 rounded-control has-[[role=listbox]:focus-visible]:outline-3 has-[[role=listbox]:focus-visible]:-outline-offset-4 has-[[role=listbox]:focus-visible]:outline-ring sm:-mx-6">{children}</div>
)

const idOf = (l: Line) => ('happening' in l ? l.happening.id : 'day' in l ? l.day : Object.keys(l)[0])

function Told({ line: l, id, on, lost, opens, closes, onChoose }: { line: Line; id: string; on: boolean; lost: boolean; /** The rail begins at it, or ends. */ opens: boolean; closes: boolean; onChoose: (t: number) => void }) {
  const moves = 'flex h-10 items-center transition-[transform,background-color] duration-panel ease-out-soft'
  const style = { transform: lost ? undefined : `translateY(${CUT}px)` }
  if ('label' in l || 'gap' in l) {
    return (
      <div role="presentation" className={cn(moves, 'text-caption', 'label' in l ? 'font-medium text-fg-muted' : 'pl-22 text-fg-subtle')} style={style}>
        {'label' in l ? l.label : 'Deployments before this are not listed'}
      </div>
    )
  }
  const t = momentOfLine(l)!
  const h = 'happening' in l ? l.happening : null
  const now = 'end' in l && l.now
  // To the second, as the moment itself: one of the same minute then stands on the side it belongs to.
  const clock = now ? '' : clockTime(h?.at ?? new Date(t).toISOString())
  const end = now ? 'Now' : 'end' in l ? 'The last moment' : 'The first moment'
  const quiet = lost || !h
  return (
    <div id={id} role="option" aria-selected={on} aria-label={`${clock} ${h ? said(h) : end}`.trim()} onClick={() => onChoose(t)} className={cn(moves, 'group -mx-2 cursor-default gap-3 rounded-control px-2 hover:bg-surface-2')} style={style}>
      <span className={cn('w-14 shrink-0 text-caption tabular-nums', lost ? 'text-fg-subtle' : 'text-fg-muted')}>{clock}</span>
      <span aria-hidden className="relative flex w-2 shrink-0 items-center justify-center self-stretch">
        <span className={cn('absolute left-1/2 w-px -translate-x-1/2 bg-border-strong', opens ? 'top-1/2' : 'top-0', closes ? 'bottom-1/2' : 'bottom-0')} />
        <span className={cn('relative size-2 rounded-full ring-4 ring-surface transition-colors duration-panel group-hover:ring-surface-2', !h || h.kind === 'backup' ? 'border-[1.5px] border-fg-subtle bg-surface' : lost ? 'bg-fg-subtle' : 'bg-fg')} />
      </span>
      <span className={cn('min-w-0 flex-1 truncate text-body transition-colors duration-panel', quiet && 'text-fg-subtle')}>
        {h ? said(h) : end}
        {h?.detail && <span className={cn('ml-2 transition-colors duration-panel', lost ? 'text-fg-subtle' : 'text-fg-muted')}>{h.detail}</span>}
      </span>
    </div>
  )
}

/** A day's lines hang together: the rail begins under its name and ends above the next. */
const opens = (l: Line | undefined) => !l || 'label' in l || 'gap' in l
const closes = (l: Line | undefined) => !l || 'label' in l || 'gap' in l

function said(h: Happening): string {
  if (h.kind === 'deploy') return h.failed ? `${h.service} failed to deploy` : `${h.service} deployed`
  // Known from the backup made before it, not how it ended.
  return { restore: 'Restore started', import: 'Import started', backup: 'Backup' }[h.kind]
}

const Loading = () => (
  <Well>
    <div role="status" aria-label="Loading" className="animate-appear overflow-hidden px-5 pt-4 sm:px-6">
      {['w-12', 'w-24', 'w-64', 'w-12', 'w-52', 'w-36', 'w-60'].map((w, i) => (
        <div key={i} className="flex h-10 items-center">
          <Skeleton className={cn('h-3', w, w !== 'w-12' && 'ml-22')} />
        </div>
      ))}
    </div>
  </Well>
)
