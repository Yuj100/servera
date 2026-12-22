import { ChevronDown } from 'lucide-react'
import { useId, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input, Select, Switch } from '@/components/ui/Input'
import { MenuCheckItem, MenuContent, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { Segmented } from '@/components/ui/Tabs'
import type { BlockKind, DashboardBlock } from '@/lib/types'
import { inMenu, isNamed, KINDS, nameOf } from './dashboard'

/** What a block on Health shows, for which services, and under what name. */
export function BlockDialog({
  block,
  onClose,
  services,
  onSave,
}: {
  block: DashboardBlock | undefined
  onClose: () => void
  services: Array<{ id: string; name: string }>
  onSave: (b: DashboardBlock) => void
}) {
  // What it was about stays while it closes.
  const [kept, setKept] = useState(block)
  if (block && kept !== block) setKept(block)
  return (
    <DialogRoot open={!!block} onOpenChange={(o) => !o && onClose()}>
      {kept && (
        <DialogContent title={`Edit ${inMenu(nameOf(kept))}`}>
          <BlockForm key={kept.id} block={kept} services={services} onSave={onSave} onCancel={onClose} />
        </DialogContent>
      )}
    </DialogRoot>
  )
}

const STATUS = [
  { value: '', label: 'All' },
  { value: '2xx', label: '2xx' },
  { value: '4xx', label: '4xx' },
  { value: '5xx', label: '5xx' },
] as const

function BlockForm({ block, services, onSave, onCancel }: { block: DashboardBlock; services: Array<{ id: string; name: string }>; onSave: (b: DashboardBlock) => void; onCancel: () => void }) {
  const id = useId()
  const [kind, setKind] = useState<BlockKind>(block.kind)
  const [name, setName] = useState(isNamed(block) ? block.title : '')
  const [description, setDescription] = useState(block.description ?? '')
  // One that is gone from the project is no longer chosen.
  const [chosen, setChosen] = useState(() => (block.services ?? []).filter((x) => services.some((s) => s.id === x)))
  const [query, setQuery] = useState(block.query ?? '')
  const [errorsOnly, setErrorsOnly] = useState(!!block.errorsOnly)
  const [status, setStatus] = useState<string>(block.status ?? '')
  const lines = kind === 'logs'
  const usual = nameOf({ kind, errorsOnly: lines && errorsOnly })
  const toggle = (s: string) => setChosen((c) => (c.includes(s) ? c.filter((x) => x !== s) : [...c, s]))

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        onSave({
          id: block.id,
          wide: block.wide,
          kind,
          title: name.trim() || usual,
          description: description.trim() || undefined,
          services: kind !== 'usage' && chosen.length ? chosen : undefined,
          query: lines ? query.trim() || undefined : undefined,
          errorsOnly: lines && errorsOnly ? true : undefined,
          status: kind === 'http_logs' ? status || undefined : undefined,
        })
      }}
    >
      <Field label="Name" htmlFor={`${id}-name`}>
        <Input id={`${id}-name`} value={name} placeholder={usual} maxLength={120} autoComplete="off" onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Shows" htmlFor={`${id}-kind`}>
        <Select id={`${id}-kind`} value={kind} onChange={(e) => setKind(e.target.value as BlockKind)}>
          {KINDS.map((k) => (
            <option key={k} value={k}>
              {inMenu(nameOf({ kind: k }))}
            </option>
          ))}
        </Select>
      </Field>
      {kind !== 'usage' && services.length > 1 && (
        <Field label="Services" htmlFor={`${id}-services`}>
          <MenuRoot>
            <MenuTrigger
              id={`${id}-services`}
              className="flex h-10 w-full items-center gap-2 rounded-control bg-[var(--field)] px-3.5 text-left text-body transition-[box-shadow] focus:outline-none focus-visible:shadow-[inset_0_0_0_1.5px_var(--fg)] data-[state=open]:shadow-[inset_0_0_0_1.5px_var(--fg)]"
            >
              <span className="min-w-0 flex-1 truncate">
                {services
                  .filter((s) => chosen.includes(s.id))
                  .map((s) => s.name)
                  .join(', ') || 'All'}
              </span>
              <ChevronDown aria-hidden className="size-4 shrink-0 text-fg-muted" />
            </MenuTrigger>
            <MenuContent align="start" className="max-h-80 w-(--radix-dropdown-menu-trigger-width) overflow-y-auto">
              <MenuCheckItem checked={chosen.length === 0} onChange={() => setChosen([])}>
                All
              </MenuCheckItem>
              <MenuSeparator />
              {services.map((s) => (
                <MenuCheckItem key={s.id} checked={chosen.includes(s.id)} onChange={() => toggle(s.id)}>
                  {s.name}
                </MenuCheckItem>
              ))}
            </MenuContent>
          </MenuRoot>
        </Field>
      )}
      {lines && (
        <>
          <Field label="Search" htmlFor={`${id}-query`}>
            <Input id={`${id}-query`} value={query} placeholder="timeout" maxLength={200} autoComplete="off" spellCheck={false} onChange={(e) => setQuery(e.target.value)} />
          </Field>
          <div className="flex items-center justify-between gap-4">
            <label htmlFor={`${id}-errors`} className="text-body font-medium">
              Errors only
            </label>
            <Switch id={`${id}-errors`} label="Errors only" checked={errorsOnly} onChange={setErrorsOnly} />
          </div>
        </>
      )}
      {kind === 'http_logs' && (
        <div className="flex items-center justify-between gap-4">
          <span className="text-body font-medium">Status</span>
          <Segmented label="Status" value={status} onChange={setStatus} options={STATUS} />
        </div>
      )}
      <Field label="Description" htmlFor={`${id}-description`}>
        <Input id={`${id}-description`} value={description} placeholder="Optional" maxLength={500} autoComplete="off" onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary">
          Save
        </Button>
      </DialogFooter>
    </form>
  )
}
