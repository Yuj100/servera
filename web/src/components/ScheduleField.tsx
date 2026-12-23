import { useState } from 'react'
import { isSchedule, nextRuns } from '@/lib/cron'
import { Field, Input } from './ui/Input'

const FORM = 'Use five fields for minute, hour, day, month and weekday, like 30 6 * * 1-5.'

/** A schedule as cron writes it, with the next times it means. What is wrong with it shows once it is left. */
export function ScheduleField({ id, value, onChange, never }: { id: string; value: string; onChange: (expr: string) => void; /** Why nothing runs at these times, in their place. */ never?: string | false }) {
  const [now] = useState(() => Date.now())
  const [left, setLeft] = useState(false)
  const wrong = left && !!value.trim() && !isSchedule(value)
  const next = never ? `${never}.` : nextRuns(value, now)
  return (
    <Field
      label="Cron expression"
      htmlFor={id}
      hint={next ? `In UTC. ${next}` : 'Minute, hour, day, month and weekday, in UTC.'}
      error={wrong && FORM}
      wants={!isSchedule(value) && FORM}
    >
      <Input
        id={id}
        autoFocus
        spellCheck={false}
        autoComplete="off"
        autoCapitalize="none"
        className="font-mono"
        placeholder="30 6 * * 1-5"
        value={value}
        aria-invalid={wrong || undefined}
        onChange={(e) => {
          onChange(e.target.value)
          setLeft(false)
        }}
        onBlur={() => setLeft(true)}
      />
    </Field>
  )
}
