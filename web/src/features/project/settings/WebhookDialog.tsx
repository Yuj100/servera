import { X } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { CopyField } from '@/components/ui/CopyField'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { DoneButton } from '@/components/ui/DoneButton'
import { Form, Wanted } from '@/components/ui/Form'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { Segmented } from '@/components/ui/Tabs'
import { ChannelMark } from '@/features/settings/notifications/ChannelMark'
import { counted } from '@/features/settings/notifications/kinds'
import { useTested } from '@/features/settings/notifications/useTested'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { Environment, Webhook, WebhookEventInfo } from '@/lib/types'
import { headersInput, problemsOf, receiverOf, titleOf, urlProblem, whichOf, type HeaderRow, type Which } from './webhooks'

interface Props {
  projectId: string
  environments: Environment[]
  catalog: WebhookEventInfo[]
  /** The one to change; none adds one. */
  webhook?: Webhook
  /** The project's others, which its name must tell it apart from. */
  others: Webhook[]
  open: boolean
  onClose: () => void
  onSaved: (w: Webhook) => void
}

/**
 * Adding or changing a webhook: where it goes and what it gets, tried out on the way in as a channel
 * of the installation is (ChannelForm); for a receiver of one's own, then its secret.
 */
export function WebhookDialog(props: Props) {
  const { webhook, open, onClose, onSaved } = props
  const [made, setMade] = useState<{ secret: string; arrived: boolean }>()
  const [seen, setSeen] = useState(false)
  const close = () => {
    setSeen(!!made)
    onClose()
  }
  return (
    // Left while it was added, it comes back with the secret, which is shown only once.
    <DialogRoot open={open || (!!made && !seen)} onOpenChange={(o) => !o && close()}>
      <DialogContent
        title={made ? 'Copy the Signing Secret' : webhook ? `Edit ${titleOf(webhook)}` : 'Add Webhook'}
        description={made && `${made.arrived ? 'The test arrived. ' : ''}Each request’s X-Servera-Signature is made with this secret, which is not shown again.`}
      >
        <DialogStep step={made ? 'secret' : 'form'}>
          {made ? (
            <>
              <CopyField value={made.secret} label="Copy secret" />
              <DialogFooter>
                <DialogCancel variant="primary" onClick={close}>Done</DialogCancel>
              </DialogFooter>
            </>
          ) : (
            <WebhookForm
              {...props}
              onSaved={(w, secret) => {
                onSaved(w)
                if (secret) setMade({ secret, arrived: !!w.lastDeliveryAt })
                else onClose()
              }}
            />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

function WebhookForm({ projectId, environments, catalog, webhook, others, onClose, onSaved }: Omit<Props, 'onSaved'> & { onSaved: (w: Webhook, secret?: string) => void }) {
  const [url, setUrl] = useState('')
  const [name, setName] = useState(webhook?.name ?? '')
  const was = webhook && whichOf(webhook.events, catalog)
  const [which, setWhich] = useState<Which>(was ?? 'problems')
  const [events, setEvents] = useState(webhook?.events ?? problemsOf(catalog))
  /** null: all of them, later ones too. */
  const [only, setOnly] = useState<string[] | null>(webhook?.environmentIds.length ? webhook.environmentIds : null)
  const [headers, setHeaders] = useState<HeaderRow[]>(() => (webhook?.headerNames ?? []).map((n, i) => ({ key: i, name: n, value: '', stored: true })))

  const typed = url.trim()
  const receiver = typed || !webhook ? receiverOf(typed) : webhook.format
  const own = environments.filter((e) => !e.preview || only?.includes(e.id))
  // Its URL names it: a second one of the same name has to be told apart.
  const taken = others.map(titleOf)
  const title = titleOf({ name: '', format: receiver, url: typed || (webhook?.url ?? '') })
  const twin = taken.includes(title)
  const suggested = counted(title, taken)
  // Where it goes, and what goes along: only what is new, on a change.
  const target = { ...(typed && { url: typed }), headers: headersInput(headers, webhook?.headerNames ?? []) }
  const input = {
    ...target,
    name: name.trim() || (twin ? suggested : ''),
    events: which === 'all' ? ['*'] : which === 'problems' ? problemsOf(catalog) : events,
    environmentIds: only ?? [],
  }
  // Only what reaches somewhere is worth a test: a new name saves at once.
  const reaches = !webhook || !!typed || Object.keys(target.headers).length > 0
  const tested = useTested({
    test: () => api.checkWebhook(projectId, { ...target, ...(webhook && { webhookId: webhook.id }) }),
    save: async (checked): Promise<{ webhook: Webhook; secret?: string }> =>
      webhook ? { webhook: await api.updateWebhook(webhook.id, { ...input, checked }) } : api.createWebhook(projectId, { ...input, url: typed, checked }),
    // Slack and Discord read no signature.
    goesOn: (r) => !!r.secret && r.webhook.format === 'servera',
    onSaved: (r) => onSaved(r.webhook, r.webhook.format === 'servera' ? r.secret : undefined),
  })
  // What went wrong was about where it went then.
  const where = JSON.stringify(target)
  const [tried, setTried] = useState(where)
  const problem = tried === where ? tested.problem : null
  const wrong = problem && urlProblem(problem.is.summary)
  const run = (how: 'test' | 'anyway' | 'plain') => {
    if (tried !== where) tested.clear()
    setTried(where)
    tested.run(how)
  }
  const setHeader = (key: number, o: Partial<HeaderRow>) => setHeaders((rows) => rows.map((r) => (r.key === key ? { ...r, ...o } : r)))

  const nameField = (!!webhook || twin) && (
    <Field label="Name" htmlFor="webhook-name">
      <Input id="webhook-name" maxLength={80} autoComplete="off" placeholder={suggested} value={name} onChange={(e) => setName(e.target.value)} />
    </Field>
  )
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => run(reaches ? 'test' : 'plain')}
    >
      {webhook && nameField}
      <Field label="URL" htmlFor="webhook-url" hint={webhook && 'Leave it empty to keep this one.'} error={wrong} wants={!typed && !webhook && 'Paste the URL'}>
        <div className="relative">
          <Input
            id="webhook-url"
            type="url"
            spellCheck={false}
            autoComplete="off"
            placeholder={webhook ? webhook.url : 'https://example.com/alerts'}
            aria-invalid={!!wrong || undefined}
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            className="pr-10!"
          />
          {receiver !== 'servera' && <ChannelMark kind={receiver} className="pointer-events-none absolute inset-y-0 right-3.5 my-auto size-4 animate-fade-in" />}
        </div>
      </Field>
      {!webhook && nameField}

      <fieldset className="flex flex-col">
        <legend className="mb-2 text-body font-medium">What it gets</legend>
        <Segmented<Which>
          label="What it gets"
          value={which}
          onChange={(v) => {
            // The ticks start from what was sent until now.
            if (v === 'some' && which !== 'some') setEvents(which === 'all' ? catalog.map((e) => e.type) : problemsOf(catalog))
            setWhich(v)
          }}
          className="self-start"
          options={[
            { value: 'problems', label: 'Problems' },
            { value: 'all', label: 'Everything' },
            { value: 'some', label: 'Only Some' },
          ]}
        />
        {which === 'some' && (
          <Wanted wants={events.length === 0 && 'Choose an event'}>
            <EventTicks catalog={catalog} value={events} onChange={setEvents} />
          </Wanted>
        )}
      </fieldset>

      {(own.length > 1 || only) && (
        <fieldset className="flex flex-col">
          <legend className="mb-2 text-body font-medium">Environments</legend>
          <Segmented
            label="Environments"
            value={only ? 'some' : 'all'}
            onChange={(v) => setOnly(v === 'all' ? null : (only ?? []))}
            className="self-start"
            options={[
              { value: 'all', label: 'All' },
              { value: 'some', label: 'Only Some' },
            ]}
          />
          {only && (
            <Wanted wants={only.length === 0 && 'Choose an environment'}>
              <div className="-mx-2.5 mt-2 grid animate-expand sm:grid-cols-2">
                {own.map((e) => (
                  <Tick key={e.id} on={only.includes(e.id)} onChange={(on) => setOnly(on ? [...only, e.id] : only.filter((id) => id !== e.id))}>
                    {e.name}
                  </Tick>
                ))}
              </div>
            </Wanted>
          )}
        </fieldset>
      )}

      {headers.length > 0 && (
        <div className="flex flex-col gap-2">
          <p className="text-body font-medium">Headers</p>
          {headers.map((h) => (
            <Wanted key={h.key} wants={headerWants(h)}>
              <div className="flex items-center gap-2">
                <Input
                  aria-label="Header name"
                  placeholder="Name"
                  className="flex-2 font-mono placeholder:font-sans"
                  spellCheck={false}
                  autoComplete="off"
                  readOnly={h.stored}
                  autoFocus={!h.stored}
                  value={h.name}
                  onChange={(e) => setHeader(h.key, { name: e.target.value })}
                />
                <Input
                  aria-label={`Value of ${h.name || 'the header'}`}
                  type="password"
                  placeholder={h.stored ? 'Leave empty to keep it' : 'Value'}
                  className="flex-3 font-mono placeholder:font-sans"
                  autoComplete="new-password"
                  value={h.value}
                  onChange={(e) => setHeader(h.key, { value: e.target.value })}
                />
                <IconButton label={`Remove ${h.name || 'header'}`} tooltip={false} className="-mr-2" onClick={() => setHeaders((rows) => rows.filter((r) => r.key !== h.key))}>
                  <X className="size-4" />
                </IconButton>
              </div>
            </Wanted>
          ))}
        </div>
      )}
      {problem && !wrong && <ProblemNote problem={problem.is} raw={problem.raw} />}
      <DialogFooter
        // Slack and Discord read none.
        aside={
          receiver === 'servera' && (
            <Button variant="ghost" className="-ml-4" onClick={() => setHeaders((rows) => [...rows, { key: Math.max(-1, ...rows.map((r) => r.key)) + 1, name: '', value: '' }])}>
              Add Header
            </Button>
          )
        }
      >
        <DialogCancel onClick={onClose} />
        {problem?.raw && (
          <Button disabled={tested.busy} onClick={() => run('anyway')}>
            {webhook ? 'Save Anyway' : 'Add Anyway'}
          </Button>
        )}
        <DoneButton type="submit" variant="primary" done={tested.arrived} doneLabel="Delivered" loading={tested.busy}>
          {webhook ? (reaches ? 'Test and Save' : 'Save') : 'Test and Add'}
        </DoneButton>
      </DialogFooter>
    </Form>
  )
}

/** One of the two alone is no header. */
const headerWants = (h: HeaderRow) => (h.value && !h.name.trim() ? 'Enter its name' : !h.stored && h.name.trim() && !h.value ? 'Enter its value' : undefined)

/** Every event by its group; a group's own tick takes or leaves all of it. */
function EventTicks({ catalog, value, onChange }: { catalog: WebhookEventInfo[]; value: string[]; onChange: (events: string[]) => void }) {
  const groups = [...new Set(catalog.map((e) => e.group))]
  const set = (types: string[], on: boolean) => onChange(on ? [...new Set([...value, ...types])] : value.filter((t) => !types.includes(t)))
  return (
    <div className="-mx-2.5 mt-2 flex animate-expand flex-col gap-2">
      {groups.map((g) => {
        const items = catalog.filter((e) => e.group === g)
        const on = items.filter((e) => value.includes(e.type)).length
        return (
          <div key={g} role="group" aria-label={g}>
            <Tick
              strong
              on={on === items.length}
              mixed={on > 0}
              onChange={(next) =>
                set(
                  items.map((e) => e.type),
                  next,
                )
              }
            >
              {g}
            </Tick>
            <div className="grid pl-7 sm:grid-cols-2">
              {items.map((e) => (
                <Tick key={e.type} on={value.includes(e.type)} title={e.description} onChange={(next) => set([e.type], next)}>
                  {e.label}
                </Tick>
              ))}
            </div>
          </div>
        )
      })}
    </div>
  )
}

function Tick({ on, mixed, strong, title, onChange, children }: { on: boolean; mixed?: boolean; strong?: boolean; title?: string; onChange: (on: boolean) => void; children: string }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={on || (mixed ? 'mixed' : false)}
      aria-description={title}
      title={title}
      onClick={() => onChange(!on)}
      className={cn('flex h-9 min-w-0 items-center gap-3 rounded-control px-2.5 text-left text-body transition-colors hover:bg-surface-2', strong && 'w-full font-medium')}
    >
      <CheckboxMark checked={on} mixed={mixed} />
      <span className="min-w-0 truncate">{children}</span>
    </button>
  )
}
