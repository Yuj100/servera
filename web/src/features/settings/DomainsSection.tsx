import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Circle, LoaderCircle, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Group, Section, StatusLine, rowClass, Dot } from '@/components/OldPane'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { CopyInline } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { keys } from '@/lib/queries'
import type { DomainCheck, DomainsState, DomainTodo } from '@/lib/types'
import { noIdentity } from '@/lib/identity'
import { Identity } from './Identity'

/**
 * The installation's two domains (ADR 0095): the dashboard's, and the one apps get their names
 * under. A move is proven before it happens: the new names are served next to the current ones
 * until each answers as this installation; then one step switches, and the old names keep
 * answering until they are retired.
 */
export function DomainsSection() {
  const st = useQuery({
    queryKey: keys.domainsSettings,
    queryFn: api.domainsSettings,
    // While a move is proven its checks change on their own; after it, the to-do list ticks itself.
    refetchInterval: (q) => (q.state.data?.move ? 5000 : q.state.data?.previous ? 15000 : false),
  })
  const [changing, setChanging] = useState(false)

  if (st.isPending) return <SkeletonRows rows={3} />
  if (st.error) return <ErrorState message={errorMessage(st.error)} />
  const d = st.data

  return (
    <div className="flex flex-col gap-10">
      <StatusLine
        tone={d.move ? 'change' : d.previous || d.freeNameError ? 'warning' : 'success'}
        line={<span className="truncate">{d.panel}</span>}
        detail={
          d.fixed
            ? 'Set by SERVERA_PUBLIC_URL on the server: change it there.'
            : d.free && d.freeNameError
              ? `The free name could not be renewed: ${d.freeNameError}. It stays for 30 days, and renewal is tried again on its own.`
              : d.free
                ? `A free name from Servera. Apps get theirs under *.${d.base}; use a domain of your own any time.`
              : `Apps get their names under *.${d.base}.`
        }
        action={
          !d.fixed &&
          !d.move &&
          !d.previous && (
            <Button size="sm" variant={d.free ? 'primary' : 'secondary'} onClick={() => setChanging(true)}>
              {d.free ? 'Use Your Own Domain' : 'Change'}
            </Button>
          )
        }
      />
      {d.move && <Moving d={d} />}
      {d.previous && <Grace d={d} />}
      <ChangeDialog open={changing} onOpenChange={setChanging} d={d} />
    </div>
  )
}

// ---- choosing the names ---------------------------------------------------------------------------

/** Names under a domain a person types: the dashboard at servera.<it>, apps under apps.<it>. */
const suggest = (domain: string) => {
  const d = domain.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '').replace(/^\*\./, '')
  return d ? { panel: `servera.${d}`, base: `apps.${d}` } : { panel: '', base: '' }
}

function ChangeDialog({ open, onOpenChange, d }: { open: boolean; onOpenChange: (o: boolean) => void; d: DomainsState }) {
  const qc = useQueryClient()
  const [domain, setDomain] = useState('')
  const [custom, setCustom] = useState(false)
  const [names, setNames] = useState({ panel: '', base: '' })
  const target = custom ? names : suggest(domain)
  // Checked a moment after typing stops: a name half typed is not worth asking about.
  const [asked, setAsked] = useState(target)
  useEffect(() => {
    const t = setTimeout(() => setAsked(target), 400)
    return () => clearTimeout(t)
  }, [target.panel, target.base]) // eslint-disable-line react-hooks/exhaustive-deps
  const checked = useQuery({
    queryKey: keys.domainsCheck(asked.panel, asked.base),
    queryFn: () => api.checkDomains(asked.panel, asked.base),
    enabled: open && !!asked.panel && !!asked.base,
    meta: { silent: true },
  })
  const check: DomainCheck | null = asked.panel === target.panel && asked.base === target.base ? (checked.data ?? null) : null
  const stage = useMutation({
    mutationFn: () => api.stageDomainMove(target.panel, target.base),
    meta: { silent: true },
    onSuccess: (st) => {
      qc.setQueryData(keys.domainsSettings, st)
      onOpenChange(false)
      setDomain('')
      setCustom(false)
    },
  })
  const problems = check?.problems ?? []
  const renames = check?.renames ?? []
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent
        size="lg"
        title={d.free ? 'Use your own domain' : 'Change the domains'}
        description="Nothing changes until the new names answer here. Then you confirm, and the old ones keep working until you retire them."
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            if (check?.valid) stage.mutate()
          }}
        >
          {!custom ? (
            <Field label="Your domain" htmlFor="domain-own" hint={target.panel ? `Dashboard ${target.panel} · apps *.${target.base}` : 'example.com, or a name below it'}>
              <Input id="domain-own" value={domain} placeholder="example.com" spellCheck={false} autoComplete="off" onChange={(e) => setDomain(e.target.value)} />
            </Field>
          ) : (
            <>
              <Field label="Dashboard" htmlFor="domain-panel">
                <Input id="domain-panel" value={names.panel} placeholder="servera.example.com" spellCheck={false} onChange={(e) => setNames({ ...names, panel: e.target.value.trim().toLowerCase() })} />
              </Field>
              <Field label="Apps" htmlFor="domain-base" hint="Each app gets a name under it, as web-shop.apps.example.com.">
                <Input id="domain-base" value={names.base} placeholder="apps.example.com" spellCheck={false} onChange={(e) => setNames({ ...names, base: e.target.value.trim().toLowerCase() })} />
              </Field>
            </>
          )}
          <button
            type="button"
            className="self-start text-caption font-medium text-fg-muted hover:text-fg"
            onClick={() => {
              if (!custom) setNames(target.panel ? target : { panel: d.panel, base: d.base })
              setCustom(!custom)
            }}
          >
            {custom ? 'Use one domain for both' : 'Choose each name'}
          </button>
          {problems.length > 0 && (
            <ul className="flex flex-col gap-1 text-body text-danger">
              {problems.slice(0, 4).map((p) => (
                <li key={p.message}>{p.message}</li>
              ))}
            </ul>
          )}
          {check?.valid && (
            <p className="text-body text-fg-muted">
              {renames.length > 0
                ? `${renames.length} app ${renames.length === 1 ? 'address moves' : 'addresses move'} under *.${target.base}.`
                : 'No app addresses change.'}
              {check.certificateWarning && ' Certificates for that many new names can take days (Let’s Encrypt’s weekly limit); the old names answer meanwhile.'}
            </p>
          )}
          {stage.error && <p className="text-body text-danger">{errorMessage(stage.error)}</p>}
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" disabled={!check?.valid} loading={stage.isPending}>
              Continue
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

// ---- proving them ---------------------------------------------------------------------------------

function Moving({ d }: { d: DomainsState }) {
  const qc = useQueryClient()
  const m = d.move!
  const [confirm, setConfirm] = useState(false)
  const set = (st: DomainsState) => qc.setQueryData(keys.domainsSettings, st)
  const cancel = useMutation({ mutationFn: api.cancelDomainMove, onSuccess: () => void qc.invalidateQueries({ queryKey: keys.domainsSettings }) })
  const recheck = useMutation({ mutationFn: api.checkDomainMove, onSuccess: set })
  const records = m.records ?? []
  // The installer asked for it: it moves by itself once proven, unless identity providers need the
  // new address first (then it waits for Move here).
  const auto = m.origin === 'env' && (m.panel === d.panel || d.signInProviders === 0)
  // A move that should have gone by itself and did not: the person can try it here and see why.
  const stuck = auto && !!m.error
  return (
    <>
      <Section
        title={m.origin === 'env' ? `The installer asked to move to ${m.panel}` : `Moving to ${m.panel}`}
        info={
          auto
            ? 'The new names are served next to the current ones and checked every few seconds. Once they all answer here, the installation moves to them by itself.'
            : 'The new names are served next to the current ones and checked every few seconds. Nothing else changes until you confirm.'
        }
        action={
          <Button size="sm" variant="ghost" className="text-fg-muted" loading={cancel.isPending} onClick={() => cancel.mutate()}>
            Cancel
          </Button>
        }
      >
        {d.tunnel && <p className="text-body text-fg-muted">Servera creates their DNS records through the Cloudflare Tunnel.</p>}
        {records.length > 0 && (
          <div className="flex flex-col gap-2">
            <p className="text-body text-fg-muted">Create these DNS records where {m.base} is managed:</p>
            <Group>
              {records.map((r) => (
                <div key={r.type + r.name + r.value} className={cn(rowClass, 'gap-3 font-mono text-caption')}>
                  <span className="w-12 shrink-0 text-fg-subtle">{r.type}</span>
                  <span className="min-w-0 flex-1 truncate">{r.name}</span>
                  <span className="shrink-0">{r.value}</span>
                  <CopyInline value={r.value} />
                </div>
              ))}
            </Group>
          </div>
        )}
        <Group>
          {(m.checks ?? []).map((c) => (
            <div key={c.host} className={cn(rowClass, 'gap-3')}>
              {c.ok ? (
                <Check aria-hidden className="size-[18px] shrink-0 text-success" strokeWidth={2.5} />
              ) : c.detail === 'Checking…' ? (
                <LoaderCircle aria-hidden className="size-[18px] shrink-0 animate-spin text-fg-subtle" />
              ) : (
                <Circle aria-hidden className="size-[18px] shrink-0 text-fg-subtle" strokeWidth={1.5} />
              )}
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium">{c.host}</p>
                <p className="text-caption text-fg-muted">{c.detail}</p>
              </div>
            </div>
          ))}
        </Group>
        <div className="flex flex-wrap items-center gap-2">
          {(!auto || stuck) && (
            <Button variant="primary" disabled={!m.proven} onClick={() => setConfirm(true)}>
              Move
            </Button>
          )}
          <Button variant="ghost" loading={recheck.isPending} onClick={() => recheck.mutate()}>
            Check Now
          </Button>
          <span className={cn('text-caption', stuck ? 'text-danger' : 'text-fg-muted')}>
            {stuck ? m.error : auto ? 'It moves by itself once every name answers here.' : !m.proven ? 'Move is available once every name answers here.' : ''}
          </span>
        </div>
      </Section>
      <CommitDialog open={confirm} onOpenChange={setConfirm} d={d} />
    </>
  )
}

function CommitDialog({ open, onOpenChange, d }: { open: boolean; onOpenChange: (o: boolean) => void; d: DomainsState }) {
  const qc = useQueryClient()
  const m = d.move!
  const [id, setId] = useState(noIdentity)
  const [signIn, setSignIn] = useState(false)
  const panelMoves = m.panel !== d.panel
  const needsSignIn = panelMoves && d.signInProviders > 0
  const newURL = (d.panelUrl.startsWith('http://') ? 'http://' : 'https://') + m.panel
  const commit = useMutation({
    mutationFn: () => api.commitDomainMove(id.password, id.code, signIn),
    meta: { silent: true },
    onSuccess: (st) => {
      qc.setQueryData(keys.domainsSettings, st)
      onOpenChange(false)
      setId(noIdentity)
      // The dashboard now lives at the new name: go there (and sign in once).
      if (panelMoves) window.location.assign(newURL + '/settings/domains')
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={`Move to ${m.panel}?`} description="The old names keep answering until you retire them, and you can move back until then.">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            commit.mutate()
          }}
        >
          <ul className="flex list-disc flex-col gap-1.5 pl-5 text-body text-fg-muted">
            {m.renames > 0 && (
              <li>
                {m.renames} app {m.renames === 1 ? 'address moves' : 'addresses move'} under *.{m.base}.
              </li>
            )}
            {panelMoves && <li>The dashboard moves to {m.panel}: you sign in once there. Other servers follow on their own.</li>}
          </ul>
          {needsSignIn && (
            <button type="button" role="checkbox" aria-checked={signIn} onClick={() => setSignIn(!signIn)} className="flex items-start gap-2.5 text-left text-body">
              <span className="mt-0.5">
                <CheckboxMark checked={signIn} />
              </span>
              <span>
                From the move on, sign-in through your identity {d.signInProviders === 1 ? 'provider uses' : 'providers use'} the new address. I added{' '}
                <span className="font-mono text-caption">{newURL}/api/v1/auth/sso/callback</span> (for SAML, the entity ID and addresses under {newURL}/api/v1/auth/saml/) at
                {d.signInProviders === 1 ? ' it' : ' each'}.
              </span>
            </button>
          )}
          <Identity value={id} onChange={setId} />
          {commit.error && <p className="text-body text-danger">{errorMessage(commit.error)}</p>}
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" disabled={!id.password || (needsSignIn && !signIn)} loading={commit.isPending}>
              Move
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

// ---- after the move -------------------------------------------------------------------------------

function Grace({ d }: { d: DomainsState }) {
  const prev = d.previous!
  const [back, setBack] = useState(false)
  const [retire, setRetire] = useState(false)
  const todo = d.todo ?? []
  const pending = todo.filter((t) => t.state === 'pending')
  return (
    <>
      <Section
        title="Old names"
        info="They keep answering, so nothing that names them breaks. Retire them once nothing does."
        action={
          <>
            <Button size="sm" variant="ghost" className="text-fg-muted" onClick={() => setBack(true)}>
              Move Back
            </Button>
            <Button size="sm" onClick={() => setRetire(true)}>
              Retire
            </Button>
          </>
        }
      >
        <p className="text-body text-fg-muted">
          {prev.panel}
          {prev.base !== d.base && ` and *.${prev.base}`} still answer.
        </p>
      </Section>
      {todo.length > 0 && (
        <Section title="To do" count={pending.length || undefined} info="What still names the old addresses. Rows tick themselves where Servera can tell.">
          <Group>
            {todo.map((t) => (
              <TodoRow key={t.id} t={t} />
            ))}
          </Group>
        </Section>
      )}
      <ConfirmedDialog
        open={back}
        onOpenChange={setBack}
        title={`Move back to ${prev.panel}?`}
        description="The same switch the other way: every name made since moves back too, and the names in use now keep answering until you retire them."
        label="Move Back"
        run={(id) => api.moveDomainsBack(id.password, id.code, prev.panel)}
        after={(st) => {
          if (st.panel !== d.panel) window.location.assign(st.panelUrl + '/settings/domains')
        }}
      />
      <ConfirmedDialog
        open={retire}
        onOpenChange={setRetire}
        title={`Stop answering at ${prev.panel}?`}
        description={
          pending.length > 0
            ? `${pending.length} ${pending.length === 1 ? 'thing still names' : 'things still name'} the old addresses (To do above): ${pending.length === 1 ? 'it breaks' : 'they break'}. This cannot be undone.`
            : 'Anything that still names the old addresses stops working. This cannot be undone.'
        }
        label="Retire"
        danger
        typed={prev.panel}
        run={(id, typed) => api.retireDomains(id.password, id.code, typed)}
      />
    </>
  )
}

function TodoRow({ t }: { t: DomainTodo }) {
  const tone = t.state === 'done' ? 'success' : t.state === 'pending' ? 'warning' : 'neutral'
  return (
    <div className={cn(rowClass, 'items-start')}>
      <Dot tone={tone} className="mt-2" />
      <div className="min-w-0 flex-1">
        <p className="text-body font-medium">{t.title}</p>
        {t.detail && <p className="mt-0.5 text-caption text-fg-muted">{t.detail}</p>}
        {(t.items ?? []).length > 0 && (
          <ul className="mt-1.5 flex flex-col gap-1 text-caption text-fg-muted">
            {t.items!.slice(0, 20).map((i) => (
              <li key={i} className="break-words">
                {i}
              </li>
            ))}
            {t.items!.length > 20 && <li>and {t.items!.length - 20} more</li>}
          </ul>
        )}
        {(t.values ?? []).length > 0 && (
          <dl className="mt-2 flex flex-col gap-1">
            {t.values!.map((v) => (
              <div key={v.label} className="flex flex-wrap items-center gap-x-3 text-caption">
                <dt className="w-44 shrink-0 text-fg-subtle">{v.label}</dt>
                <dd className="min-w-0 flex-1 break-all font-mono">{v.value}</dd>
                <CopyInline value={v.value} />
              </div>
            ))}
          </dl>
        )}
      </div>
      {t.state === 'done' && <Check aria-hidden className="mt-0.5 size-4 shrink-0 text-success" />}
      {t.state === 'pending' && <X aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />}
    </div>
  )
}

/** A step that needs the password (and a code when two-step sign-in is on), and for some a name typed. */
function ConfirmedDialog({
  open,
  onOpenChange,
  title,
  description,
  label,
  danger,
  typed,
  run,
  after,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  title: string
  description: string
  label: string
  danger?: boolean
  typed?: string
  run: (id: typeof noIdentity, typed: string) => Promise<DomainsState>
  after?: (st: DomainsState) => void
}) {
  const qc = useQueryClient()
  const [id, setId] = useState(noIdentity)
  const [name, setName] = useState('')
  const go = useMutation({
    mutationFn: () => run(id, name),
    meta: { silent: true },
    onSuccess: (st) => {
      qc.setQueryData(keys.domainsSettings, st)
      onOpenChange(false)
      setId(noIdentity)
      setName('')
      after?.(st)
    },
  })
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={title} description={description}>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            go.mutate()
          }}
        >
          {typed && (
            <Field label={`Type ${typed} to confirm`} htmlFor="domains-typed">
              <Input id="domains-typed" value={name} spellCheck={false} autoComplete="off" onChange={(e) => setName(e.target.value)} />
            </Field>
          )}
          <Identity value={id} onChange={setId} />
          {go.error && <p className="text-body text-danger">{errorMessage(go.error)}</p>}
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant={danger ? 'danger' : 'primary'} disabled={!id.password || (!!typed && name.trim() !== typed)} loading={go.isPending}>
              {label}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}
