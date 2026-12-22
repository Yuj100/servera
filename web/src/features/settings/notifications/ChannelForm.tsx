import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogFooter } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { Field, Input } from '@/components/ui/Input'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { Segmented } from '@/components/ui/Tabs'
import { api } from '@/lib/api'
import { pluralize } from '@/lib/format'
import type { NotificationChannel, NotificationSettings } from '@/lib/types'
import { defaultName, eventsOf, nameAfter, scopeOf, type ChannelKind, type Scope, type Target } from './kinds'
import { useTested } from './useTested'

/**
 * What every kind of channel comes down to: where it goes (the fields of its kind), what it is told,
 * and a test on the way in, so that one nobody can be reached through is not saved by mistake.
 */
export function ChannelForm({
  kind,
  channel,
  settings,
  target,
  ready,
  backLabel,
  onBack,
  onSaved,
  children,
}: {
  kind: ChannelKind
  /** The one being changed; without it, one is added. */
  channel?: NotificationChannel
  settings: NotificationSettings
  /** Where it goes. On a change, only what is new. */
  target: Target
  /** Enough is typed to try it. */
  ready: boolean
  backLabel: string
  onBack: () => void
  onSaved: (channel: NotificationChannel, secret?: string) => void
  children: ReactNode
}) {
  const others = settings.channels.filter((c) => c.id !== channel?.id)
  const was = channel && scopeOf(channel.events, settings)
  const [scope, setScope] = useState<Scope>(was ?? 'problems')
  const [name, setName] = useState<string | null>(null)
  const taken = others.map((c) => c.name)
  const suggested = channel ? nameAfter(channel, target, taken) : defaultName(kind, target, taken)
  const called = name?.trim() || suggested
  const input = {
    ...target,
    ...(called !== channel?.name && { name: called }),
    ...(scope !== was && scope !== 'some' && { events: eventsOf(scope, settings) }),
  }
  // Only what reaches somewhere is worth a test: a new name saves at once.
  const reaches = !channel || Object.keys(target).length > 0
  const tested = useTested({
    test: () => api.checkNotificationChannel({ ...input, ...(channel ? { channelId: channel.id } : { kind }) }),
    save: async (checked): Promise<{ channel: NotificationChannel; secret?: string }> =>
      channel ? { channel: await api.updateNotificationChannel(channel.id, { ...input, checked }) } : api.createNotificationChannel({ ...input, kind, checked }),
    goesOn: (r) => !!r.secret,
    onSaved: (r) => onSaved(r.channel, r.secret),
  })
  // What went wrong was about where it went then.
  const where = JSON.stringify(target)
  const [tried, setTried] = useState(where)
  const problem = tried === where ? tested.problem : null
  const run = (how: 'test' | 'anyway' | 'plain') => {
    if (tried !== where) tested.clear()
    setTried(where)
    tested.run(how)
  }

  // A webhook's address says nothing about its channel: a second one has to be told apart by name.
  const asksName = !!channel || ((kind === 'slack' || kind === 'discord') && others.some((c) => c.kind === kind))
  const nameField = asksName && (
    <Field label="Name" htmlFor="channel-name">
      <Input id="channel-name" maxLength={80} autoComplete="off" placeholder={suggested} value={name ?? (channel ? suggested : '')} onChange={(e) => setName(e.target.value)} />
    </Field>
  )
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (channel && Object.keys(input).length === 0) onBack()
        else run(reaches ? 'test' : 'plain')
      }}
    >
      {channel && nameField}
      {children}
      {!channel && nameField}
      <fieldset className="flex flex-col">
        <legend className="mb-2 text-body font-medium">What it gets</legend>
        <Segmented
          label="What it gets"
          value={scope}
          onChange={setScope}
          className="self-start"
          options={[
            { value: 'problems', label: 'Problems' },
            { value: 'all', label: 'Everything' },
            { value: 'servers', label: 'Servers Only' },
          ]}
        />
        {scope === 'some' && <p className="mt-2 text-caption text-fg-subtle">{pluralize(channel?.events.length ?? 0, 'event')}, chosen through the API</p>}
      </fieldset>
      {problem && <ProblemNote problem={problem.is} raw={problem.raw} />}
      <DialogFooter>
        <Button onClick={onBack}>{backLabel}</Button>
        {problem?.raw && (
          <Button disabled={tested.busy} onClick={() => run('anyway')}>
            {channel ? 'Save Anyway' : 'Add Anyway'}
          </Button>
        )}
        <DoneButton type="submit" variant="primary" done={tested.arrived} doneLabel="Delivered" loading={tested.busy} disabled={!ready}>
          {channel ? (reaches ? 'Test and Save' : 'Save') : 'Test and Add'}
        </DoneButton>
      </DialogFooter>
    </form>
  )
}
