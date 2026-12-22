import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import { Dot } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { CopyButton } from '@/components/ui/CopyButton'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { Steps } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { noIdentity } from '@/lib/identity'
import { keys } from '@/lib/queries'
import type { DomainsState } from '@/lib/types'
import { Identity } from '../Identity'
import { asName, movesByItself, namesUnder, newNames, sharedDomain, standing, type NewName } from './move'

/**
 * Changing the installation's addresses (ADR 0095), walked through: the names, the DNS records to
 * make for them, and the move, which a person confirms once both names answer here. It can be closed
 * on the way: the rows say how far it is, and open it where it stands.
 */
export function AddressDialog({ d, field, open, onOpenChange }: { d: DomainsState; field: 'panel' | 'base'; open: boolean; onOpenChange: (open: boolean) => void }) {
  const byItself = movesByItself(d)
  const ready = !!d.move && (byItself ? !!d.move.error : d.move.proven)
  // Found while it is looked at: the last check is seen before the next step takes its place.
  const [seen, setSeen] = useState(ready)
  useEffect(() => {
    if (!ready || seen) return
    const t = setTimeout(() => setSeen(true), 1400)
    return () => clearTimeout(t)
  }, [ready, seen])
  const step = !d.move ? 'names' : ready && seen ? 'move' : 'records'
  const close = () => onOpenChange(false)

  const names = newNames(d)
  const zone = sharedDomain(names.map((n) => n.name))
  const many = names.reduce((n, x) => n + x.records.length, 0)
  const head: { title: string; description?: ReactNode } = {
    names: { title: d.free ? 'Use your own domain' : 'Change the addresses', description: 'Nothing changes until the new names answer here.' },
    records: d.tunnel
      ? { title: 'Setting up the new names', description: 'Servera makes their DNS records through the Cloudflare Tunnel.' }
      : {
          title: many === 1 ? 'Make this DNS record' : 'Make these DNS records',
          description: `${zone ? `Where ${zone} is managed. ` : ''}Servera looks for ${many === 1 ? 'it' : 'them'} and ${byItself ? 'moves there' : 'goes on'} by itself.`,
        },
    move: { title: `Move to ${d.move && d.move.panel !== d.panel ? d.move.panel : `*.${d.move?.base}`}?` },
  }[step]

  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" title={<span className="break-words">{head.title}</span>} description={head.description}>
        <DialogStep step={step}>
          {step === 'names' ? <Names d={d} field={field} onCancel={close} /> : step === 'records' ? <Records names={names} onCancelled={close} /> : <Move d={d} onDone={close} />}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

/** The names: one domain for both, or each of its own. */
function Names({ d, field, onCancel }: { d: DomainsState; field: 'panel' | 'base'; onCancel: () => void }) {
  const qc = useQueryClient()
  const [domain, setDomain] = useState('')
  const [each, setEach] = useState(!d.free)
  const [own, setOwn] = useState({ panel: d.panel, base: d.base })
  const target = each ? { panel: asName(own.panel), base: asName(own.base) } : namesUnder(domain)
  const changes = !!target.panel && !!target.base && (target.panel !== d.panel || target.base !== d.base)
  // Asked a moment after typing stops: a name half typed is not worth asking about.
  const [asked, setAsked] = useState(target)
  useEffect(() => {
    const t = setTimeout(() => setAsked({ panel: target.panel, base: target.base }), 400)
    return () => clearTimeout(t)
  }, [target.panel, target.base])
  const same = asked.panel === target.panel && asked.base === target.base
  const checked = useQuery({
    queryKey: keys.domainsCheck(asked.panel, asked.base),
    queryFn: () => api.checkDomains(asked.panel, asked.base),
    enabled: changes && same,
  })
  const check = changes && same ? checked.data : undefined
  const problem = (of: 'panel' | 'base') => sentence(check?.problems?.find((p) => p.field === of)?.message)
  const stage = useMutation({
    mutationFn: () => api.stageDomainMove(target.panel, target.base),
    meta: { silent: true }, // shown in the form
    onSuccess: (st) => qc.setQueryData(keys.domainsSettings, st),
  })
  // The row that was pressed is the one to change; the dialog itself goes to its first field.
  useEffect(() => {
    if (d.free || field !== 'base') return
    const f = requestAnimationFrame(() => document.getElementById('domain-base')?.focus())
    return () => cancelAnimationFrame(f)
  }, [d.free, field])
  const example = namesUnder('example.com')
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (check?.valid) stage.mutate()
      }}
    >
      {each ? (
        <>
          <Field label="Dashboard" htmlFor="domain-panel" error={problem('panel')}>
            <Input
              id="domain-panel"
              value={own.panel}
              placeholder={example.panel}
              spellCheck={false}
              autoCapitalize="none"
              autoComplete="off"
              aria-invalid={!!problem('panel')}
              onChange={(e) => setOwn({ ...own, panel: e.target.value })}
            />
          </Field>
          <Field label="New Services" htmlFor="domain-base" error={problem('base')}>
            <div className="relative">
              <span aria-hidden className="pointer-events-none absolute inset-y-0 left-3.5 flex items-center text-body text-fg-subtle">
                *.
              </span>
              <Input
                id="domain-base"
                className="pl-6"
                value={own.base}
                placeholder={example.base}
                spellCheck={false}
                autoCapitalize="none"
                autoComplete="off"
                aria-invalid={!!problem('base')}
                onChange={(e) => setOwn({ ...own, base: e.target.value })}
              />
            </div>
          </Field>
        </>
      ) : (
        <>
          <Field label="Domain" htmlFor="domain-own" error={problem('panel') ?? problem('base')}>
            <Input
              id="domain-own"
              value={domain}
              placeholder="example.com"
              spellCheck={false}
              autoCapitalize="none"
              autoComplete="off"
              aria-invalid={!!(problem('panel') ?? problem('base'))}
              onChange={(e) => setDomain(e.target.value)}
            />
          </Field>
          <div className="flex flex-col gap-2 text-body">
            {[
              ['Dashboard', target.panel || example.panel],
              ['New Services', `*.${target.base || example.base}`],
            ].map(([label, name]) => (
              <p key={label} className="flex gap-4">
                <span className="w-24 shrink-0 text-fg-muted">{label}</span>
                <span className={target.panel ? 'min-w-0 break-all' : 'min-w-0 text-fg-subtle'}>{name}</span>
              </p>
            ))}
          </div>
        </>
      )}
      <Consequence renames={check?.valid ? (check.renames?.length ?? 0) : 0} slow={!!check?.valid && check.certificateWarning} />
      {(stage.error || checked.error) && <ErrorState message={errorMessage(stage.error ?? checked.error)} />}
      <DialogFooter>
        {!each && (
          <Button
            variant="ghost"
            className="mr-auto -ml-4 max-sm:-mr-4 max-sm:w-[calc(100%+2rem)] max-sm:justify-start"
            onClick={() => {
              setOwn(target.panel ? target : { panel: '', base: '' })
              setEach(true)
            }}
          >
            Choose Each Name
          </Button>
        )}
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!check?.valid} loading={stage.isPending}>
          Continue
        </Button>
      </DialogFooter>
    </form>
  )
}

/** What the new names take with them; its line is kept, so that the answer moves nothing. */
function Consequence({ renames, slow }: { renames: number; slow: boolean }) {
  return (
    <p aria-live="polite" className="min-h-5 text-body text-fg-muted">
      {renames > 0 && <span className="animate-fade-in">{pluralize(renames, 'service address changes', 'service addresses change')} too.</span>}
      {slow && (
        <span className="mt-1 block text-warning animate-fade-in">
          Certificates for so many names can take days, because Let’s Encrypt issues a limited number a week. The old names answer meanwhile.
        </span>
      )}
    </p>
  )
}

/** The records to make, each with how it stands: looked for again and again while this is open. */
function Records({ names, onCancelled }: { names: NewName[]; onCancelled: () => void }) {
  return (
    <div className="flex flex-col">
      <ul className={cn('mb-3 grid grid-cols-[2.5rem_minmax(0,1fr)] gap-x-3', names.some((n) => n.records.length > 0) && 'sm:grid-cols-[auto_minmax(0,1fr)_auto_9.75rem]')}>
        {names.some((n) => n.records.length > 0) && (
          // The words of the form they go into.
          <li aria-hidden className={cn(line, 'text-caption text-fg-subtle max-sm:hidden')}>
            <span>Type</span>
            <span>Name</span>
            <span>Value</span>
          </li>
        )}
        {names.map((n, i) => (
          <Name key={n.name} n={n} first={i === 0} />
        ))}
      </ul>
      <DialogFooter>
        <CancelMove onCancelled={onCancelled} />
      </DialogFooter>
    </div>
  )
}

/** A line across the list's columns, which are as wide as the longest type and value need. */
const line = 'col-span-full grid grid-cols-subgrid items-center'

function Name({ n, first }: { n: NewName; first: boolean }) {
  const s = standing(n.check)
  const state = (
    <span key={s.says} role="status" className="flex shrink-0 items-center gap-2 text-body text-fg-muted animate-label-in">
      {s.is === 'ok' ? <DrawnCheck className="size-4 text-success" /> : <Dot tone="warning" className={s.is === 'waiting' ? 'animate-pulse-dot' : undefined} />}
      {s.says}
    </span>
  )
  return (
    <li className={cn('col-span-full grid grid-cols-subgrid gap-y-1 border-border py-3 not-first:border-t', first && 'max-sm:border-t-0 max-sm:pt-0')}>
      {n.records.length === 0 ? (
        <div className="col-span-full flex flex-wrap items-center gap-x-4 gap-y-1">
          <span className="min-w-0 flex-1 text-body font-medium break-all">{n.name}</span>
          {state}
        </div>
      ) : (
        n.records.map((r, i) => (
          <div key={r.type + r.value} className={cn(line, 'text-body')}>
            <span className="text-fg-muted">{r.type}</span>
            <Value text={n.name} />
            <span className="max-sm:col-start-2">
              <Value text={r.value} />
            </span>
            {i === 0 && <span className="max-sm:col-start-2 max-sm:mt-1">{state}</span>}
          </div>
        ))
      )}
      {s.fix && <p className={cn('text-caption text-warning animate-fade-in', n.records.length > 0 ? 'col-start-2 -col-end-1' : 'col-span-full')}>{s.fix}</p>}
    </li>
  )
}

/** One field of a record, to take to the form it goes into. */
function Value({ text }: { text: string }) {
  return (
    <span className="flex min-w-0 items-center gap-0.5">
      <span className="min-w-0 break-all">{text}</span>
      <CopyButton value={text} label={`Copy ${text}`} />
    </span>
  )
}

function CancelMove({ onCancelled }: { onCancelled: () => void }) {
  const qc = useQueryClient()
  const cancel = useMutation({
    mutationFn: api.cancelDomainMove,
    onSuccess: async () => {
      onCancelled()
      await qc.cancelQueries({ queryKey: keys.domainsSettings })
      void qc.invalidateQueries({ queryKey: keys.domainsSettings })
    },
  })
  return (
    <Button loading={cancel.isPending} onClick={() => cancel.mutate()}>
      Cancel the Move
    </Button>
  )
}

/** The move itself: what happens, and the password that lets it. */
function Move({ d, onDone }: { d: DomainsState; onDone: () => void }) {
  const qc = useQueryClient()
  const m = d.move!
  const [id, setId] = useState(noIdentity)
  const [told, setTold] = useState(false)
  const panelMoves = m.panel !== d.panel
  const url = (d.panelUrl.startsWith('http://') ? 'http://' : 'https://') + m.panel
  const tellFirst = panelMoves && d.signInProviders > 0
  const servers = useQuery({ queryKey: keys.nodes, queryFn: api.nodes, enabled: panelMoves }).data?.length ?? 1
  const commit = useMutation({
    mutationFn: () => api.commitDomainMove(id.password, id.code, told),
    meta: { silent: true }, // shown in the form
    onSuccess: (st) => {
      // The dashboard lives at its new name now: go on there.
      if (panelMoves) return window.location.assign(`${url}/settings/domains`)
      qc.setQueryData(keys.domainsSettings, st)
      onDone()
    },
  })
  return (
    <form
      className="flex flex-col gap-6"
      onSubmit={(e) => {
        e.preventDefault()
        commit.mutate()
      }}
    >
      {m.error && <ErrorState message={sentence(m.error)!} />}
      <Steps>
        {[
          panelMoves && `The dashboard moves there, and you sign in once at the new address.${servers > 1 ? ' Your other servers follow by themselves.' : ''}`,
          m.base !== d.base &&
            (m.renames > 0
              ? `${pluralize(m.renames, 'service address changes', 'service addresses change')} to ${m.renames === 1 ? 'a name' : 'names'} under *.${m.base}.`
              : `New services get their addresses under *.${m.base}.`),
          'The old addresses keep answering until you retire them. Until then you can move back.',
        ].filter((s) => s !== false)}
      </Steps>
      {tellFirst && (
        <div className="flex flex-col gap-3">
          <p className="text-body">
            {d.signInProviders === 1 ? 'Your sign-in provider has' : 'Your sign-in providers have'} to know the new address first. For SAML, the entity ID and the addresses are under {url}/api/v1/auth/saml/.
          </p>
          <CopyField value={`${url}/api/v1/auth/sso/callback`} label="Copy the redirect address" />
          <button type="button" role="checkbox" aria-checked={told} onClick={() => setTold(!told)} className="flex items-center gap-2.5 self-start rounded-xs text-left text-body">
            <CheckboxMark checked={told} />I added it
          </button>
        </div>
      )}
      <Identity value={id} onChange={setId} />
      {commit.error && <ErrorState message={errorMessage(commit.error)} />}
      <DialogFooter>
        <CancelMove onCancelled={onDone} />
        <Button type="submit" variant="primary" disabled={!id.password || (tellFirst && !told)} loading={commit.isPending || (commit.isSuccess && panelMoves)}>
          Move
        </Button>
      </DialogFooter>
    </form>
  )
}

/** A server's words as a sentence. */
function sentence(text: string | undefined): string | undefined {
  return text && text.charAt(0).toUpperCase() + text.slice(1)
}
