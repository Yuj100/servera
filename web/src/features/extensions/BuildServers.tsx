import { wholeNumber } from '@/features/service/settings/checks'
import { NumberField } from '@/features/service/settings/DialogForm'
import type { ServersDraft } from './settings'

const check = wholeNumber(1, 20)

/** How many build servers an extension may add. Whoever chooses it pays for them. */
export function BuildServerFields({ draft, onChange }: { draft: ServersDraft; onChange: (d: ServersDraft) => void }) {
  return (
    <div className="grid grid-cols-2 items-start gap-3">
      <NumberField label="At a Time" value={draft.most} onChange={(most) => onChange({ ...draft, most })} check={check} wants="Enter a number" />
      <NumberField label="New Ones an Hour" value={draft.hourly} onChange={(hourly) => onChange({ ...draft, hourly })} check={check} wants="Enter a number" />
    </div>
  )
}
