import { useState } from 'react'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Select, Switch } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { UpdateWindow } from '@/lib/types'
import { DAYS, DEFAULT_WINDOW, describeWindow, HOURS, hh, localHint } from '@/lib/updateWindow'
import { withValue } from './config'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { useSave, useSettings } from './useSettings'

/**
 * Update automatically (ADR 0053): a newer image of the tag is taken by itself inside a window. It
 * is the server's own setting, so it applies when it is saved and never waits for a deploy.
 */
export function AutoUpdateRows() {
  const { config, canEdit } = useSettings()
  const save = useSave()
  const [open, setOpen] = useState(false)
  const at = config.source.autoUpdate
  return (
    <>
      <SettingRow
        id="source.autoUpdate"
        title="Update automatically"
        hint="Deploys a newer image of the tag by itself."
        value={canEdit ? undefined : at ? 'On' : 'Off'}
        problem={save.error ? errorMessage(save.error) : undefined}
      >
        {canEdit && (
          <Switch label="Update automatically" checked={!!at} onChange={(on) => save.mutate((c) => withValue(c, 'source.autoUpdate', on ? DEFAULT_WINDOW : undefined))} />
        )}
      </SettingRow>
      {at && <SettingRow id="updateWindow" title="Update window" value={<WindowText at={at} />} onPress={canEdit ? () => setOpen(true) : undefined} />}
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Update Window" description="A newer image is deployed in this window, once. If that fails, the service keeps the image it has.">
          <WindowForm onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

/** The hours stay together where it takes two lines. */
function WindowText({ at }: { at: UpdateWindow }) {
  const text = describeWindow(at)
  const hours = text.search(/\d/)
  if (hours < 0) return text
  return (
    <>
      {text.slice(0, hours)}
      <span className="whitespace-nowrap">{text.slice(hours)}</span>
    </>
  )
}

function WindowForm({ onDone }: { onDone: () => void }) {
  const { config } = useSettings()
  const save = useSave()
  const [w, setW] = useState<UpdateWindow>(config.source.autoUpdate ?? DEFAULT_WINDOW)
  const days = w.days ?? []
  const toggle = (d: number) => {
    // No day chosen means every day, so the first press leaves all but that one.
    const now = days.length === 0 ? DAYS.map(([day]) => day) : days
    const next = now.includes(d) ? now.filter((x) => x !== d) : [...now, d].sort()
    setW({ ...w, days: next.length === 7 ? [] : next })
  }
  const hour = (label: string, key: 'startHour' | 'endHour') => (
    <label className="flex flex-1 flex-col gap-2">
      <span className="text-body font-medium">{label}</span>
      <Select value={w[key]} onChange={(e) => setW({ ...w, [key]: Number(e.target.value) })}>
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
    <DialogForm onDone={onDone} onSubmit={() => save.mutateAsync((c) => withValue(c, 'source.autoUpdate', w))}>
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
    </DialogForm>
  )
}
