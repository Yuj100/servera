import { useState } from 'react'
import { ScheduleField } from '@/components/ScheduleField'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Select } from '@/components/ui/Input'
import { CRON_PRESETS, describeSchedule, nextRuns } from '@/lib/cron'
import { capital } from '@/lib/format'
import { ONLY_BY_HAND, onlyByHand } from '../deployment'
import { withValue } from './config'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { useSave, useSettings, useWaiting } from './useSettings'

/** A preset's name; one that says an hour says whose. */
const named = (name: string) => (name.includes(':') ? `${name} UTC` : name)
const presetOf = (expr: string) => CRON_PRESETS.find(([, e]) => e === expr.trim())

/** A service that starts, works and exits at its times instead of staying up (ADR 0055). */
export function ScheduleRow() {
  const { ctx, config, canEdit } = useSettings()
  const [open, setOpen] = useState(false)
  const expr = config.deploy.cronSchedule ?? ''
  const preset = presetOf(expr)
  const words = preset ? named(preset[0]) : capital(describeSchedule(expr))
  // One that has no short words is told as it is written.
  const said = !expr || !!preset || !words.startsWith(expr.trim())
  return (
    <>
      <SettingRow
        id="deploy.cronSchedule"
        title="Cron schedule"
        waiting={useWaiting(['deploy.cronSchedule'])}
        value={!expr ? 'None' : said ? words : <span className="font-mono text-caption">{expr}</span>}
        note={onlyByHand(ctx.node, ctx.environment) ? ONLY_BY_HAND : said && !!expr && !preset && <span className="font-mono">{expr}</span>}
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
  const { ctx, config } = useSettings()
  const byHand = onlyByHand(ctx.node, ctx.environment)
  const save = useSave()
  const stored = config.deploy.cronSchedule ?? ''
  const [expr, setExpr] = useState(stored || CRON_PRESETS[2][1])
  const [custom, setCustom] = useState(!!stored && !presetOf(stored))
  const [opened] = useState(() => Date.now())
  const set = (schedule: string) => save.mutateAsync((c) => withValue(c, 'deploy.cronSchedule', schedule))
  return (
    <DialogForm
      onDone={onDone}
      onSubmit={() => set(expr.trim())}
      // A request is nothing without its schedule.
      removal={stored && config.source.type !== 'http' ? { label: 'Remove Schedule', run: () => set('') } : undefined}
    >
      <Field label="Runs" htmlFor="schedule-preset" hint={!custom && (byHand ? ONLY_BY_HAND : nextRuns(expr, opened))}>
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
      {custom && <ScheduleField id="schedule-expression" value={expr} onChange={setExpr} never={byHand && ONLY_BY_HAND} />}
    </DialogForm>
  )
}
