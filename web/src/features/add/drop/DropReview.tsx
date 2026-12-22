import { ChevronRight, CircleAlert } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ClipboardEvent, type KeyboardEvent, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { InfoTip } from '@/components/ui/InfoTip'
import { Field, Input, Select, Textarea } from '@/components/ui/Input'
import { Ext } from '@/components/ui/Steps'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import { readEnv } from '@/lib/pack'
import type { Variable } from './plans'
import type { Drop, DropState } from './useDrop'
import { asked, choices, NEW, OWN, ownValue, places } from './values'

/**
 * What a dropped folder becomes, and Deploy (docs/design/experience.md). It shows a field for each value
 * that only a person knows; when there is none, there is only the button.
 */
export function DropReview({ drop }: { drop: Drop }) {
  // It stays as it was while it leaves.
  const [shown, setShown] = useState<DropState>()
  if (drop.state && drop.state !== shown) setShown(drop.state)
  const state = drop.state ?? shown
  const [again, setAgain] = useState(false) // a new app, although it is there already
  const planned = state?.at === 'planned' ? state.planned : undefined
  const update = !again && !!planned?.update
  return (
    <DialogRoot
      open={!!drop.state}
      onOpenChange={(open) => {
        if (open) return
        drop.close()
        setAgain(false)
      }}
    >
      {state && (
        <DialogContent title={<span className="[overflow-wrap:anywhere]">{state.name}</span>} description={says(state, update)}>
          {state.at === 'working' && <Way done={state.done} says={state.says} />}
          {state.at === 'failed' && <Stopped problem={state.problem} again={state.packed && drop.again} drop={drop} />}
          {state.at === 'planned' &&
            (state.planned.plan.kind === 'unclear' ? (
              <Stopped problem={state.planned.plan.problem ?? ''} drop={drop} />
            ) : (
              <Review key={`${state.planned.id}${update}`} state={state} update={update} drop={drop} onInstead={planned?.update && (() => setAgain(!again))} />
            ))}
        </DialogContent>
      )}
    </DialogRoot>
  )
}

function says(state: DropState, update: boolean): string | undefined {
  if (state.at === 'working') return state.says
  if (state.at === 'failed' || state.planned.plan.kind === 'unclear') return undefined
  const { plan, update: there } = state.planned
  if (!update || !there) return plan.summary
  // On the projects page the project is what is recognised; on its map, the app.
  const what = state.place.projectId ? Object.keys(there.services).join(' and ') : there.project
  return `A new version of ${what}${there.environment === 'production' ? '' : ` in ${there.environment}`}`
}

function Way({ done, says }: { done: number; says: string }) {
  return (
    <div role="progressbar" aria-label={says} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(done * 100)} className="my-1.5 h-1.5 overflow-hidden rounded-full bg-surface-2">
      <div className="h-full rounded-full bg-accent transition-[width] duration-surface ease-out" style={{ width: `${Math.max(2, done * 100)}%` }} />
    </div>
  )
}

function Stopped({ problem, again, drop }: { problem: string; again?: () => void; drop: Drop }) {
  return (
    <div className="animate-fade-in">
      <p role="alert" className="text-body leading-relaxed text-fg-muted">
        {problem}
      </p>
      <DialogFooter>
        {again ? (
          <Button variant="primary" onClick={again}>
            Try Again
          </Button>
        ) : (
          <Button onClick={drop.choose}>Choose Another Folder…</Button>
        )}
      </DialogFooter>
    </div>
  )
}

function Review({ state, update, drop, onInstead }: { state: Extract<DropState, { at: 'planned' }>; update: boolean; drop: Drop; onInstead?: () => void }) {
  const { planned, packed } = state
  const { plan } = planned
  const { fields, own, optional } = asked(planned, packed.env, update)
  const starts = plan.apps.filter((a) => a.askStart && !(update && planned.update?.services[a.name]))
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(own.map((v) => [v.name, ownValue(v, planned, packed.env) ?? ''])))
  const [start, setStart] = useState<Record<string, string>>({})
  const [databases, setDatabases] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string>()

  const body = useRef<HTMLFormElement>(null)
  useEffect(() => {
    const first = body.current?.querySelector<HTMLElement>('[data-asked]')
    if (first) first.focus()
    else body.current?.querySelector<HTMLElement>('[type=submit]')?.focus({ focusVisible: false })
  }, [])

  const missing = fields.filter((v) => !values[v.name]?.trim())
  const still = starts.filter((a) => !start[a.name]?.trim())
  const chosen = update ? [] : places(planned, packed.env).filter((d) => d.among.length > 1)

  const deploy = async () => {
    setBusy(true)
    setProblem(undefined)
    try {
      await drop.deploy(choices(planned, packed.env, { values, start, databases }, update))
    } catch (err) {
      const text = errorMessage(err)
      setProblem(text.charAt(0).toUpperCase() + text.slice(1))
      setBusy(false)
    }
  }
  const set = (given: Record<string, string>) => setValues((v) => ({ ...v, ...given }))
  /** Enter goes to the next empty field; only the button goes on without one. */
  const onEnter = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
    e.preventDefault()
    const next = Array.from(body.current?.querySelectorAll<HTMLInputElement>('[data-asked]') ?? []).find((f) => !f.value.trim())
    if (next) next.focus()
    else void deploy()
  }
  const value = (v: Variable, needed?: boolean) => (
    <Value key={v.name} variable={v} among={plan.apps.length} value={values[v.name] ?? ''} needed={needed} known={[...fields, ...own, ...optional]} onGive={set} onKeyDown={onEnter} />
  )

  // The .env is named where its values are; what else is secret is said on its own.
  const stayed = [...new Set([...packed.left, ...plan.left].filter((l) => l.why === 'secret' && l.path && !(own.length && /(?:^|\/)\.env[^/]*$/i.test(l.path))).map((l) => l.path!))]
  const unreachable = !planned.address && plan.apps.some((a) => a.answers)
  const notes = [...plan.notes, ...(unreachable ? ['It gets an address when this Servera has a domain.'] : [])]
  const more = own.length ? `${pluralize(own.length, 'value')} from your .env${optional.length ? `, ${optional.length} optional` : ''}` : optional.length ? pluralize(optional.length, 'optional value') : ''

  return (
    <form
      ref={body}
      className="animate-fade-in"
      onSubmit={(e) => {
        e.preventDefault()
        void deploy()
      }}
    >
      <div className="flex flex-col gap-5">
        {notes.length > 0 && (
          <ul className="flex flex-col gap-2.5">
            {notes.map((n) => (
              <li key={n} className="flex gap-2.5 text-body leading-relaxed text-fg-muted">
                <CircleAlert aria-hidden className="mt-[3px] size-4 shrink-0 text-warning" />
                <span className="min-w-0 [overflow-wrap:anywhere]">{n}</span>
              </li>
            ))}
          </ul>
        )}
        {starts.map((a) => (
          <Field key={a.name} label={starts.length > 1 ? `Start command of ${a.name}` : 'Start command'} htmlFor={`start-${a.name}`} hint="Nothing in the folder says how it starts">
            <Input id={`start-${a.name}`} data-asked className="font-mono" autoComplete="off" autoCapitalize="off" spellCheck={false} value={start[a.name] ?? ''} onChange={(e) => setStart({ ...start, [a.name]: e.target.value })} onKeyDown={onEnter} />
          </Field>
        ))}
        {fields.map((v) => value(v, true))}
        {chosen.map((d) => (
          <Field key={d.kind} label={d.name} htmlFor={`db-${d.kind}`}>
            <Select id={`db-${d.kind}`} value={databases[d.kind] ?? d.among[0].id} onChange={(e) => setDatabases({ ...databases, [d.kind]: e.target.value })}>
              {d.among.map((at) => (
                <option key={at.id} value={at.id}>
                  {at.id === NEW || at.id === OWN ? at.name : `${at.name} of this project`}
                </option>
              ))}
            </Select>
          </Field>
        ))}
        {(more || stayed.length > 0) && (
          <div className="flex flex-col gap-2.5">
            {more && <More says={more}>{[...own.map((v) => value(v)), ...optional.map((v) => value(v))]}</More>}
            {stayed.length > 0 && (
              <p className="flex items-center gap-1.5 text-body text-fg-muted">
                {pluralize(stayed.length, 'file')} with secrets stayed on your computer
                <InfoTip label="Which files">
                  <span className="flex flex-col gap-1 font-mono">
                    {stayed.slice(0, 12).map((p) => (
                      <span key={p} className="[overflow-wrap:anywhere]">
                        {p}
                      </span>
                    ))}
                    {stayed.length > 12 && <span>{stayed.length - 12} more</span>}
                  </span>
                </InfoTip>
              </p>
            )}
          </div>
        )}
        {problem && (
          <p role="alert" className="text-body leading-relaxed text-danger">
            {problem}
          </p>
        )}
      </div>
      <DialogFooter>
        {onInstead && (
          <Button variant="ghost" className="mr-auto -ml-4" disabled={busy} onClick={onInstead}>
            {update ? (state.place.projectId ? 'Add It as Another App' : 'Make a New Project') : 'Make It a New Version'}
          </Button>
        )}
        <Button type="submit" variant={missing.length ? 'secondary' : 'primary'} loading={busy} disabled={still.length > 0}>
          {missing.length === 0 || busy ? 'Deploy' : missing.length === 1 ? 'Deploy Without It' : `Deploy Without ${missing.length === fields.length ? 'Them' : `${missing.length} of Them`}`}
        </Button>
      </DialogFooter>
    </form>
  )
}

/** One value. A private key has many lines and gets the room for them; a whole .env fills all it names. */
function Value({
  variable: v,
  among,
  value,
  needed,
  known,
  onGive,
  onKeyDown,
}: {
  variable: Variable
  among: number
  value: string
  needed?: boolean
  known: Variable[]
  onGive: (values: Record<string, string>) => void
  onKeyDown: (e: KeyboardEvent) => void
}) {
  const id = useId()
  const long = value.includes('\n')
  const onPaste = (e: ClipboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    const text = e.clipboardData.getData('text')
    if (!text.trim().includes('\n')) return
    const named = readEnv(text).filter(([name]) => known.some((k) => k.name === name))
    e.preventDefault()
    onGive(named.length ? Object.fromEntries(named) : { [v.name]: text.trim() })
  }
  const props = {
    id,
    value,
    onPaste,
    placeholder: v.value || undefined,
    autoComplete: 'off',
    autoCapitalize: 'off',
    spellCheck: false,
    ...(needed && { 'data-asked': true }),
  }
  return (
    <Field
      htmlFor={id}
      label={
        <span className="flex items-baseline justify-between gap-3">
          <span className="min-w-0 font-mono text-caption [overflow-wrap:anywhere]">{v.name}</span>
          {among > 1 && v.apps.length < among && <span className="shrink-0 text-caption font-normal text-fg-subtle">{v.apps.join(', ')}</span>}
        </span>
      }
      hint={v.hint && <Hint text={v.hint} />}
    >
      {long ? (
        <Textarea {...props} rows={5} className="font-mono text-caption" onChange={(e) => onGive({ [v.name]: e.target.value })} />
      ) : (
        <Input {...props} type={v.secret ? 'password' : 'text'} className="font-mono" onChange={(e) => onGive({ [v.name]: e.target.value })} onKeyDown={onKeyDown} />
      )}
    </Field>
  )
}

/** What the folder says about a value; an address in it opens. */
function Hint({ text }: { text: string }): ReactNode {
  const said = text.charAt(0).toUpperCase() + text.slice(1)
  const url = /https:\/\/[^\s)>\]"']+[^\s)>\]"'.,;:]/.exec(said)
  if (!url) return said
  return (
    <>
      {said.slice(0, url.index)}
      <Ext href={url[0]}>{url[0].replace(/^https:\/\//, '')}</Ext>
      {said.slice(url.index + url[0].length)}
    </>
  )
}

/** Values nobody has to look at, one press away. */
function More({ says, children }: { says: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="-ml-1 flex items-center gap-1 rounded-control text-body text-fg-muted transition-colors hover:text-fg">
        <ChevronRight aria-hidden className={cn('size-4 transition-transform duration-press', open && 'rotate-90')} />
        {says}
      </button>
      {open && <div className="mt-4 flex flex-col gap-5 animate-fade-in">{children}</div>}
    </div>
  )
}
