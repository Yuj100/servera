import { Button } from '@/components/ui/Button'
import { Field, Select } from '@/components/ui/Input'
import { PopoverContent, PopoverRoot, PopoverTrigger } from '@/components/ui/Popover'
import type { AuditKind } from '@/lib/auditLog'
import type { AuditActor } from '@/lib/types'

/** What the log is narrowed to; both empty: nothing is left out. */
export interface Narrowed {
  who: string
  kind: string
}

/** The log by person and by kind. While it is narrowed, the button says to what. */
export function LogFilter({ people, kinds, value, onChange }: { people: AuditActor[]; kinds: AuditKind[]; value: Narrowed; onChange: (v: Narrowed) => void }) {
  const name = (a: AuditActor) => a.name || a.email || ''
  const who = people.find((a) => a.id === value.who)
  const kind = kinds.find((k) => k.id === value.kind)
  const says = [who && name(who), kind?.label].filter(Boolean).join(' · ')
  return (
    <PopoverRoot>
      <PopoverTrigger asChild>
        <Button size="sm" variant={says ? 'secondary' : 'ghost'} aria-label={says ? `Filter: ${says}` : undefined} className={says ? 'max-w-[60%] min-w-0 shrink' : '-mr-2'}>
          <span className="truncate">{says || 'Filter'}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-64 flex-col gap-4 p-4">
        <Field label="Who" htmlFor="log-who">
          <Select id="log-who" value={value.who} onChange={(e) => onChange({ ...value, who: e.target.value })}>
            <option value="">Everyone</option>
            {people.map((a) => (
              <option key={a.id} value={a.id}>
                {name(a)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="What" htmlFor="log-what">
          <Select id="log-what" value={value.kind} onChange={(e) => onChange({ ...value, kind: e.target.value })}>
            <option value="">Everything</option>
            {kinds.map((k) => (
              <option key={k.id} value={k.id}>
                {k.label}
              </option>
            ))}
          </Select>
        </Field>
        {says && <Button onClick={() => onChange({ who: '', kind: '' })}>Clear</Button>}
      </PopoverContent>
    </PopoverRoot>
  )
}
