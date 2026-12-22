import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select } from '@/components/ui/Input'
import { CRON_PRESETS, isSchedule, nextRun } from '@/lib/cron'
import { dayTime, relativeTime } from '@/lib/format'
import { withValue } from './config'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

/** A preset's name; one that says an hour says whose. */
const named = (name: string) => (name.includes(':') ? `${name} UTC` : name)
const presetOf = (expr: string) => CRON_PRESETS.find(([, e]) => e === expr.trim())

/** A service that starts, works and exits at its times instead of staying up (ADR 0055). */
export function ScheduleRow() {
  const { config, canEdit } = useSettings()
  const [open, setOpen] = useState(false)
  const expr = config.deploy.cronSchedule ?? ''
  const preset = presetOf(expr)
  return (
    <>
      <SettingRow
        id="deploy.cronSchedule"
        title="Cron schedule"
        waiting={useWaiting(['deploy.cronSchedule'])}
        value={!expr ? 'None' : preset ? named(preset[0]) : <span className="font-mono text-caption">{expr}</span>}
        onPress={canEdit ? () => setOpen(true) : undefined}
      />
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent title="Cron Schedule" description="It starts at these times and exits when its work is done, instead of staying up.">
          <ScheduleForm onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function ScheduleForm({ onDone }: { onDone: () => void }) {
  const { config } = useSettings()
  const save = useSave()
  const stored = config.deploy.cronSchedule ?? ''
  const [expr, setExpr] = useState(stored || CRON_PRESETS[2][1])
  const [custom, setCustom] = useState(!!stored && !presetOf(stored))
  const [left, setLeft] = useState(false)
  const [opened] = useState(() => new Date())
  const next = nextRun(expr, opened)
  const set = (schedule: string) => save.mutateAsync((c) => withValue(c, 'deploy.cronSchedule', schedule))
  const when = next && `Next run ${dayTime(next.toISOString())} your time, ${relativeTime(next.toISOString(), opened.getTime())}`
  return (
    <DialogForm
      disabled={!isSchedule(expr)}
      onDone={onDone}
      onSubmit={() => set(expr.trim())}
      extra={
        stored && (
          <Button variant="destructive" loading={save.isPending && !save.variables} onClick={() => void set('').then(onDone)}>
            Remove Schedule
          </Button>
        )
      }
    >
      <Field label="Runs" htmlFor="schedule-preset" hint={!custom && when}>
        <Select
          id="schedule-preset"
          value={custom ? 'custom' : expr.trim()}
          onChange={(e) => {
            setCustom(e.target.value === 'custom')
            if (e.target.value !== 'custom') setExpr(e.target.value)
          }}
        >
          {CRON_PRESETS.map(([name, e]) => (
            <option key={e} value={e}>
              {named(name)}
            </option>
          ))}
          <option value="custom">Custom</option>
        </Select>
      </Field>
      {custom && (
        <Field
          label="Cron expression"
          htmlFor="schedule-expression"
          hint={when ?? 'Minute, hour, day, month and weekday, in UTC.'}
          error={left && !isSchedule(expr) ? 'Use five fields for minute, hour, day, month and weekday, like 30 6 * * 1-5.' : undefined}
        >
          <Input
            id="schedule-expression"
            autoFocus
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="none"
            className="font-mono"
            value={expr}
            aria-invalid={(left && !isSchedule(expr)) || undefined}
            onChange={(e) => {
              setExpr(e.target.value)
              setLeft(false)
            }}
            onBlur={() => setLeft(true)}
          />
        </Field>
      )}
    </DialogForm>
  )
}
