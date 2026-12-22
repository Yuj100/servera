import { useMutation } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input } from '@/components/ui/Input'
import { Segmented } from '@/components/ui/Tabs'
import { ChannelMark } from '@/features/settings/notifications/ChannelMark'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { Environment, Webhook, WebhookEventInfo } from '@/lib/types'
import { addressProblem, headersInput, problemsOf, receiverOf, titleOf, whichOf, type HeaderRow, type Which } from './webhooks'

interface Props {
  projectId: string
  environments: Environment[]
  catalog: WebhookEventInfo[]
  /** The one to change; none adds one. */
  webhook?: Webhook
  open: boolean
  onClose: () => void
  onSaved: (w: Webhook) => void
}

/** Adding or changing a webhook: where it goes and what is sent there; for a receiver of one's own, then its secret. */
export function WebhookDialog(props: Props) {
  const { webhook, open, onClose, onSaved } = props
  const [secret, setSecret] = useState('')
  const [seen, setSeen] = useState(false)
  const close = () => {
    setSeen(!!secret)
    onClose()
  }
  return (
    // Left while it was added, it comes back with the secret, which is shown only once.
    <DialogRoot open={open || (!!secret && !seen)} onOpenChange={(o) => !o && close()}>
      <DialogContent
        size="lg"
        title={secret ? 'Copy the Signing Secret' : webhook ? `Edit ${titleOf(webhook)}` : 'Add Webhook'}
        description={secret && "Each request's X-Servera-Signature is made with it. It is not shown again."}
      >
        <DialogStep step={secret ? 'secret' : 'form'}>
          {secret ? (
            <>
              <CopyField value={secret} label="Copy secret" />
              <DialogFooter>
                <Button variant="primary" onClick={close}>
                  Done
                </Button>
              </DialogFooter>
            </>
          ) : (
            <WebhookForm
              {...props}
              onSaved={(w, made) => {
                onSaved(w)
                if (made) setSecret(made)
                else onClose()
              }}
            />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

function WebhookForm({ projectId, environments, catalog, webhook, onClose, onSaved }: Omit<Props, 'onSaved'> & { onSaved: (w: Webhook, secret?: string) => void }) {
  const [url, setUrl] = useState('')
  const [name, setName] = useState(webhook?.name ?? '')
  const [which, setWhich] = useState<Which>(webhook ? whichOf(webhook.events, catalog) : 'problems')
  const [events, setEvents] = useState(webhook?.events ?? problemsOf(catalog))
  /** null: all of them, later ones too. */
  const [only, setOnly] = useState<string[] | null>(webhook?.environmentIds.length ? webhook.environmentIds : null)
  const [headers, setHeaders] = useState<HeaderRow[]>(() => (webhook?.headerNames ?? []).map((n, i) => ({ key: i, name: n, value: '', stored: true })))
  const [missing, setMissing] = useState(false)

  const receiver = url || !webhook ? receiverOf(url) : webhook.format
  const own = environments.filter((e) => !e.preview || only?.includes(e.id))
  const save = useMutation({
    mutationFn: async () => {
      const input = {
        name: name.trim(),
        events: which === 'all' ? ['*'] : which === 'problems' ? problemsOf(catalog) : events,
        environmentIds: only ?? [],
        headers: headersInput(headers, webhook?.headerNames ?? []),
      }
      if (webhook) return { webhook: await api.updateWebhook(webhook.id, { ...input, ...(url.trim() && { url: url.trim() }) }) }
      return api.createWebhook(projectId, { ...input, url: url.trim() })
    },
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => onSaved(r.webhook, 'secret' in r && r.webhook.format === 'servera' ? r.secret : undefined),
  })
  const why = save.error ? errorMessage(save.error) : ''
  const address = addressProblem(why)
  const setHeader = (key: number, o: Partial<HeaderRow>) => setHeaders((rows) => rows.map((r) => (r.key === key ? { ...r, ...o } : r)))
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        const none = (which === 'some' && events.length === 0) || only?.length === 0
        setMissing(none)
        if (!none) save.mutate()
      }}
    >
      <Field label="Address" htmlFor="webhook-url" hint={webhook && 'Leave empty to keep it'} error={address}>
        <div className="relative">
          <Input
            id="webhook-url"
            type="url"
            required={!webhook}
            spellCheck={false}
            autoComplete="off"
            placeholder={webhook ? webhook.url : 'https://'}
            aria-invalid={!!address || undefined}
            value={url}
            onChange={(e) => {
              setUrl(e.target.value)
              if (address) save.reset()
            }}
            className="pr-10!"
          />
          {receiver !== 'servera' && <ChannelMark kind={receiver} className="pointer-events-none absolute inset-y-0 right-3.5 my-auto size-4 animate-fade-in" />}
        </div>
      </Field>
      <Field label="Name" htmlFor="webhook-name">
        <Input id="webhook-name" maxLength={80} autoComplete="off" placeholder={titleOf({ name: '', format: receiver, url: url || webhook?.url || 'Optional' })} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>

      <fieldset className="flex flex-col">
        <legend className="mb-2 text-body font-medium">Events</legend>
        <Segmented<Which>
          label="Events"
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
        {which === 'some' ? (
          <EventTicks catalog={catalog} value={events} onChange={setEvents} />
        ) : (
          <p className="mt-2 text-caption text-fg-subtle">{which === 'problems' ? 'Crashes, failures and monitors' : 'Also every deployment and recovery'}</p>
        )}
        {missing && which === 'some' && events.length === 0 && <Missing>Choose at least one event</Missing>}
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
            <div className="-mx-2.5 mt-2 grid animate-expand sm:grid-cols-2">
              {own.map((e) => (
                <Tick key={e.id} on={only.includes(e.id)} onChange={(on) => setOnly(on ? [...only, e.id] : only.filter((id) => id !== e.id))}>
                  {e.name}
                </Tick>
              ))}
            </div>
          )}
          {missing && only?.length === 0 && <Missing>Choose at least one environment</Missing>}
        </fieldset>
      )}

      {headers.length > 0 && (
        <div className="flex flex-col gap-2">
          <p className="text-body font-medium">Headers</p>
          {headers.map((h) => (
            <div key={h.key} className="flex items-center gap-2">
              <Input
                aria-label="Header name"
                placeholder="Name"
                className="flex-2 font-mono placeholder:font-sans"
                spellCheck={false}
                autoComplete="off"
                required={!!h.value}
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
                required={!h.stored && !!h.name}
                value={h.value}
                onChange={(e) => setHeader(h.key, { value: e.target.value })}
              />
              <IconButton label={`Remove ${h.name || 'header'}`} tooltip={false} className="-mr-2" onClick={() => setHeaders((rows) => rows.filter((r) => r.key !== h.key))}>
                <X className="size-4" />
              </IconButton>
            </div>
          ))}
        </div>
      )}

      {why && !address && <ErrorState message={why} />}
      <DialogFooter>
        {/* Slack and Discord read none. */}
        {receiver === 'servera' && (
          <Button
            variant="ghost"
            className="mr-auto -ml-4"
            onClick={() => setHeaders((rows) => [...rows, { key: Math.max(-1, ...rows.map((r) => r.key)) + 1, name: '', value: '' }])}
          >
            Add Header
          </Button>
        )}
        <Button onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={save.isPending}>
          {webhook ? 'Save' : 'Add'}
        </Button>
      </DialogFooter>
    </form>
  )
}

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

function Missing({ children }: { children: string }) {
  return (
    <p role="alert" className="mt-2 text-caption text-danger">
      {children}
    </p>
  )
}
