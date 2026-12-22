import { Select } from '@/components/ui/Input'
import { cn } from '@/lib/cn'
import type { UpdateWindow } from '@/lib/types'
import { DAYS, HOURS, hh, localHint } from '@/lib/updateWindow'

/** The days and hours in which something may update by itself: an image (ADR 0053), or Servera (ADR 0104). */
export function UpdateWindowFields({ value: w, onChange }: { value: UpdateWindow; onChange: (w: UpdateWindow) => void }) {
  const days = w.days ?? []
  const toggle = (d: number) => {
    // No day chosen means every day, so the first press leaves all but that one.
    const now = days.length === 0 ? DAYS.map(([day]) => day) : days
    const next = now.includes(d) ? now.filter((x) => x !== d) : [...now, d].sort()
    onChange({ ...w, days: next.length === 7 ? [] : next })
  }
  const hour = (label: string, key: 'startHour' | 'endHour') => (
    <label className="flex flex-1 flex-col gap-2">
      <span className="text-body font-medium">{label}</span>
      <Select value={w[key]} onChange={(e) => onChange({ ...w, [key]: Number(e.target.value) })}>
        {HOURS.map((h) => (
          <option key={h} value={h}>
            {hh(h)} UTC
          </option>
        ))}
      </Select>
    </label>
  )
  const local = localHint(w)
  const note = w.startHour === w.endHour ? 'Any time of the day.' : [w.startHour > w.endHour && 'Past midnight, into the next day.', local && `${local}.`].filter(Boolean).join(' ')
  return (
    <div className="flex flex-col gap-5">
      <div role="group" aria-label="Days" className="flex justify-between gap-1">
        {DAYS.map(([d, letter, name]) => {
          const on = days.length === 0 || days.includes(d)
          return (
            <button
              key={d}
              type="button"
              aria-pressed={on}
              aria-label={name}
              title={name}
              // The last day cannot go: none would mean all of them again.
              disabled={on && days.length === 1}
              onClick={() => toggle(d)}
              className={cn('grid size-10 place-items-center rounded-full text-body font-medium transition-colors', on ? 'bg-accent text-accent-fg' : 'bg-surface-2 text-fg-muted hover:text-fg')}
            >
              {letter}
            </button>
          )
        })}
      </div>
      <div className="flex flex-col gap-2">
        <div className="flex gap-3">
          {hour('From', 'startHour')}
          {hour('To', 'endHour')}
        </div>
        {note && <p className="text-caption text-fg-muted">{note}</p>}
      </div>
    </div>
  )
}
