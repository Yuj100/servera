import { Input } from '@/components/ui/Input'
import { wholeNumber } from '@/features/service/settings/checks'
import { NumberField } from '@/features/service/settings/DialogForm'
import { FieldRow } from './SettingFields'
import type { ServersDraft } from './settings'

interface Props {
  draft: ServersDraft
  onChange: (d: ServersDraft) => void
}

const check = wholeNumber(1, 20)
const WANTS = 'Enter a number'
const fields = [
  { key: 'most', label: 'At a Time' },
  { key: 'hourly', label: 'New Ones an Hour' },
] as const

/** How many build servers an extension may add, as rows of a pane. Whoever chooses it pays for them. */
export function BuildServerRows({ draft, onChange }: Props) {
  return fields.map(({ key, label }) => {
    const wrong = check(draft[key])
    return (
      <FieldRow key={key} id={`servers-${key}`} label={label} narrow error={wrong} wants={wrong ?? (!draft[key] && WANTS)}>
        {(problem) => (
          <Input
            id={`servers-${key}`}
            inputMode="numeric"
            autoComplete="off"
            value={draft[key]}
            aria-invalid={!!problem || undefined}
            aria-description={problem}
            onChange={(e) => onChange({ ...draft, [key]: e.target.value.replace(/\D/g, '') })}
          />
        )}
      </FieldRow>
    )
  })
}

/** The same in a dialog. */
export function BuildServerFields({ draft, onChange }: Props) {
  return (
    <div className="grid grid-cols-2 items-start gap-3">
      {fields.map(({ key, label }) => (
        <NumberField key={key} label={label} value={draft[key]} onChange={(v) => onChange({ ...draft, [key]: v })} check={check} wants={WANTS} />
      ))}
    </div>
  )
}
