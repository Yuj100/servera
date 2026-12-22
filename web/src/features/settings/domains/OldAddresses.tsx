import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { Dot } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { noIdentity } from '@/lib/identity'
import { keys } from '@/lib/queries'
import type { DomainsState, DomainTodo } from '@/lib/types'
import { Identity } from '../Identity'

const order = { pending: 0, info: 1, done: 2 }

/** The addresses from before a move: what still uses them, and the two ways out, back or for good. */
export function OldAddresses({
  d,
  again,
  open,
  onOpenChange,
}: {
  d: DomainsState
  /** It opened because someone wants to change the addresses again: one move at a time. */
  again: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const [step, setStep] = useState<'list' | 'back' | 'retire'>('list')
  const prev = d.previous
  if (!prev) return null
  const todo = [...(d.todo ?? [])].sort((a, b) => order[a.state] - order[b.state])
  const pending = todo.filter((t) => t.state === 'pending').length
  // A move may have changed one of the two only.
  const two = prev.panel !== d.panel && prev.base !== d.base
  const both = two ? `${prev.panel} and *.${prev.base}` : prev.panel !== d.panel ? prev.panel : `*.${prev.base}`
  const them = two ? 'them' : 'it'
  const head = {
    list: { title: 'Old addresses', description: `${both} still ${two ? 'answer' : 'answers'}, so nothing that uses ${them} breaks.${again ? ` Retire ${them} before you change the addresses again.` : ''}` },
    back: { title: `Move back to ${prev.panel !== d.panel ? prev.panel : `*.${prev.base}`}?`, description: 'Every name made since the move goes back too. The addresses in use now keep answering until you retire them.' },
    retire: {
      title: `Retire ${two ? 'the old addresses' : both}?`,
      description: `${both} ${two ? 'stop' : 'stops'} answering for good${pending > 0 ? `, and ${pluralize(pending, `thing that still uses ${them} breaks`, `things that still use ${them} break`)}` : ''}. This cannot be undone.`,
    },
  }[step]
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={<span className="break-words">{head.title}</span>} description={head.description}>
        <DialogStep step={step}>
          {step === 'list' ? (
            <>
              <ul className="flex flex-col divide-y divide-border">
                {todo.map((t) => (
                  <Todo key={t.id} t={t} />
                ))}
              </ul>
              <DialogFooter>
                <Button onClick={() => setStep('back')}>Move Back…</Button>
                <Button onClick={() => setStep('retire')}>Retire…</Button>
              </DialogFooter>
            </>
          ) : (
            <Confirmed
              key={step}
              label={step === 'back' ? 'Move Back' : 'Retire'}
              danger={step === 'retire'}
              typed={step === 'retire' ? prev.panel : undefined}
              run={(id, name) => (step === 'back' ? api.moveDomainsBack(id.password, id.code, prev.panel) : api.retireDomains(id.password, id.code, name))}
              goesTo={(st) => (step === 'back' && st.panel !== d.panel ? `${st.panelUrl}/settings/domains` : null)}
              onCancel={() => setStep('list')}
              onDone={() => onOpenChange(false)}
            />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

/** One thing that may still use an old address: its name, and on a press what to do about it. */
function Todo({ t }: { t: DomainTodo }) {
  const [open, setOpen] = useState(false)
  const items = t.items ?? []
  const values = t.values ?? []
  const mark = t.state === 'done' ? <DrawnCheck className="size-4 text-success" /> : <Dot tone={t.state === 'pending' ? 'warning' : 'neutral'} />
  if (t.state === 'done') {
    return (
      <li className="flex min-h-[52px] items-center gap-4 text-body text-fg-muted">
        <span className="flex w-4 justify-center">{mark}</span>
        {t.title}
      </li>
    )
  }
  return (
    <li>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="group flex min-h-[52px] w-full items-center gap-4 rounded-control text-left">
        <span className="flex w-4 shrink-0 justify-center">{mark}</span>
        <span className="min-w-0 flex-1 text-body font-medium">{t.title}</span>
        {items.length > 0 && <span className="shrink-0 text-body text-fg-muted tabular-nums">{items.length} left</span>}
        <ChevronDown aria-hidden className={cn('size-4 shrink-0 text-fg-subtle transition-[rotate,color] duration-surface group-hover:text-fg', open && 'rotate-180')} />
      </button>
      {open && (
        <div className="flex flex-col gap-2.5 pb-4 pl-8 text-body text-fg-muted animate-expand">
          {t.detail && <p>{t.detail}</p>}
          {items.length > 0 && (
            <ul className="flex flex-col gap-1.5 text-fg">
              {items.slice(0, 20).map((i) => (
                <li key={i} className="break-words">
                  {i}
                </li>
              ))}
              {items.length > 20 && <li className="text-fg-muted">And {items.length - 20} more</li>}
            </ul>
          )}
          {values.length > 0 && (
            <dl className="flex flex-col gap-1">
              {values.map((v) => (
                <div key={v.label} className="flex flex-col sm:flex-row sm:items-center sm:gap-4">
                  <dt className="w-32 shrink-0">{v.label}</dt>
                  <dd className="flex min-w-0 flex-1 items-center gap-1 text-fg">
                    <span className="min-w-0 break-all">{v.value}</span>
                    {!v.value.includes(' ') && <CopyButton value={v.value} label={`Copy ${v.label}`} />}
                  </dd>
                </div>
              ))}
            </dl>
          )}
        </div>
      )}
    </li>
  )
}

/** A step that needs the password (and a code when two-step sign-in is on), and one a name typed. */
function Confirmed({
  label,
  danger,
  typed,
  run,
  goesTo,
  onCancel,
  onDone,
}: {
  label: string
  danger?: boolean
  typed?: string
  run: (id: typeof noIdentity, name: string) => Promise<DomainsState>
  /** Where the dashboard is after it, when that is another address. */
  goesTo: (st: DomainsState) => string | null
  onCancel: () => void
  onDone: () => void
}) {
  const qc = useQueryClient()
  const [id, setId] = useState(noIdentity)
  const [name, setName] = useState('')
  const go = useMutation({
    mutationFn: () => run(id, name.trim()),
    meta: { silent: true }, // shown in the form
    onSuccess: (st) => {
      const url = goesTo(st)
      if (url) return window.location.assign(url)
      onDone()
      qc.setQueryData(keys.domainsSettings, st)
    },
  })
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        go.mutate()
      }}
    >
      {typed && (
        <Field label={<span className="break-words">Type {typed} to confirm</span>} htmlFor="domains-typed">
          <Input id="domains-typed" value={name} spellCheck={false} autoCapitalize="none" autoComplete="off" onChange={(e) => setName(e.target.value)} />
        </Field>
      )}
      <Identity value={id} onChange={setId} />
      {go.error && <ErrorState message={errorMessage(go.error)} />}
      <DialogFooter>
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={!id.password || (!!typed && name.trim() !== typed)} loading={go.isPending || (go.isSuccess && !!goesTo(go.data))}>
          {label}
        </Button>
      </DialogFooter>
    </form>
  )
}
