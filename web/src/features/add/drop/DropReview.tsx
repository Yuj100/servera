import { CircleAlert } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ClipboardEvent, type KeyboardEvent, type ReactNode } from 'react'
import { CodeField } from '@/components/code/CodeField'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Disclosure } from '@/components/ui/Disclosure'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { Ext } from '@/components/ui/Steps'
import { chooseFolder } from '@/lib/dropped'
import { pluralize } from '@/lib/format'
import { readEnv } from '@/lib/pack'
import type { Place, Variable } from './plans'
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
        <DialogContent title={state.name} description={says(state, update)}>
          {state.at === 'working' && <Way done={state.done} says={state.says} />}
          {state.at === 'failed' && <Stopped problem={state.problem} again={state.packed && drop.again} drop={drop} place={state.place} />}
          {state.at === 'planned' &&
            (state.planned.plan.kind === 'unclear' ? (
              <Stopped problem={state.planned.plan.problem ?? ''} drop={drop} place={state.place} />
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
  return `A new version of ${what}${there.environment === 'production' ? '' : ` in ${there.environment}`}${there.address ? `, ${there.address}` : ''}`
}

function Way({ done, says }: { done: number; says: string }) {
  return (
    <div role="progressbar" aria-label={says} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(done * 100)} className="my-1.5 h-1.5 overflow-hidden rounded-full bg-surface-2">
      <div className="h-full rounded-full bg-accent transition-[width] duration-surface ease-out" style={{ width: `${Math.max(2, done * 100)}%` }} />
    </div>
  )
}

function Stopped({ problem, again, drop, place }: { problem: string; again?: () => void; drop: Drop; place: Place }) {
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
          <Button onClick={() => chooseFolder((what) => drop.open(what, place))}>Choose Another Folder…</Button>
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
  const [error, setError] = useState<unknown>()
  const [pressed, setPressed] = useState(false)

  const body = useRef<HTMLFormElement>(null)
  useEffect(() => {
    const first = body.current?.querySelector<HTMLElement>('[data-asked]')
    if (first) first.focus()
    // Enter puts something new online, but does not replace what is there: that is read first.
    else if (!update) body.current?.querySelector<HTMLElement>('[type=submit]')?.focus({ focusVisible: false })
  }, [update])

  const missing = fields.filter((v) => !values[v.name]?.trim())
  const still = starts.filter((a) => !start[a.name]?.trim())
  const chosen = update ? [] : places(planned, packed.env).filter((d) => d.among.length > 1)

  const deploy = async () => {
    setPressed(true)
    if (still.length > 0) return document.getElementById(`start-${still[0].name}`)?.focus()
    setBusy(true)
    setError(undefined)
    try {
      await drop.deploy(choices(planned, packed.env, { values, start, databases }, update))
    } catch (err) {
      setError(err)
      setBusy(false)
    }
  }
  const set = (given: Record<string, string>) => setValues((v) => ({ ...v, ...given }))
  /** Enter goes to the next empty field; only the button goes on without one. */
  const onEnter = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
    e.preventDefault()
    const next = Array.from(body.current?.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>('[data-asked]') ?? []).find((f) => !f.value.trim())
    if (next) next.focus()
    else void deploy()
  }
  const value = (v: Variable, needed?: boolean) => (
    <Value key={v.name} variable={v} among={plan.apps.length} value={values[v.name] ?? ''} needed={needed} known={[...fields, ...own, ...optional]} onGive={set} onKeyDown={onEnter} />
  )

  // The .env is named where its values are; what else is secret is said on its own. An archive was sent
  // as it is (`files` is 0), and the server left them out.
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
          <Field key={a.name} label={starts.length > 1 ? `Start command of ${a.name}` : 'Start command'} htmlFor={`start-${a.name}`} hint="Nothing in the folder says how it starts" error={pressed && !start[a.name]?.trim() ? 'Type the command that starts it' : undefined}>
            <CodeField lang="shell" box="min-h-10" id={`start-${a.name}`} aria-invalid={(pressed && !start[a.name]?.trim()) || undefined} data-asked value={start[a.name] ?? ''} onChange={(e) => setStart({ ...start, [a.name]: e.target.value })} onKeyDown={onEnter} />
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
          <div className="-my-1.5 divide-y divide-border">
            {more && (
              <Disclosure title={more} inset="">
                <div className="flex flex-col gap-5 pt-1">{[...own, ...optional].map((v) => value(v))}</div>
              </Disclosure>
            )}
            {stayed.length > 0 && (
              <Disclosure title={`${pluralize(stayed.length, 'file')} with secrets ${packed.files ? 'stayed on your computer' : 'left out'}`} inset="">
                <ul className="flex flex-col gap-1 font-mono text-caption wrap-anywhere text-fg-muted">
                  {stayed.map((p) => (
                    <li key={p}>{p}</li>
                  ))}
                </ul>
              </Disclosure>
            )}
          </div>
        )}
      </div>
      <DialogFooter
        over={!!error && <FormError error={error} />}
        aside={
          onInstead && (
            <Button variant="ghost" className="-ml-4" disabled={busy} onClick={onInstead}>
              {update ? (state.place.projectId ? 'Add It as Another App' : 'Make a New Project') : 'Make It a New Version'}
            </Button>
          )
        }
      >
        <Button type="submit" variant={missing.length ? 'secondary' : 'primary'} loading={busy}>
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
        <CodeField {...props} lang="value" small box="max-h-60 min-h-30" onChange={(e) => onGive({ [v.name]: e.target.value })} />
      ) : (
        <Input {...props} type={v.secret ? 'password' : 'text'} className="font-mono" onChange={(e) => onGive({ [v.name]: e.target.value })} onKeyDown={onKeyDown} />
      )}
    </Field>
  )
}

/** What the folder says about a value; an address in it opens. */
function Hint({ text }: { text: string }): ReactNode {
  // A comment begins like a sentence; an example value stays as it is written.
  const said = /^\p{L}+(?:[\s,]|:\s)/u.test(text) ? text.charAt(0).toUpperCase() + text.slice(1) : text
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
