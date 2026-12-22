import { useMutation, useQuery } from '@tanstack/react-query'
import { Check, Megaphone, User, Users } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { Spinner } from '@/components/ui/Spinner'
import { Ext, Steps } from '@/components/ui/Steps'
import { listClass } from '@/components/OldPane'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { keys } from '@/lib/queries'
import type { ChannelProblem, NotificationChannel, TelegramChat } from '@/lib/types'
import { ChannelMark } from './ChannelMark'
import { KINDS, kindLabel, type ChannelKind } from './kinds'

const EMPTY = { name: '', url: '', botToken: '', chatId: '', chatName: '', email: '' }
type Form = typeof EMPTY

// What a pasted bot token looks like (123456789:AAH…); anything else is not looked up.
const BOT_TOKEN = /^\d{3,20}:[A-Za-z0-9_-]{20,}$/

/** What a channel is sent: everything, or only alerts about the servers and Servera itself. */
export function ScopeChoice({ value, onChange }: { value: 'all' | 'platform'; onChange: (v: 'all' | 'platform') => void }) {
  return (
    <div role="radiogroup" aria-label="What it gets" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
      <Choice on={value === 'all'} onSelect={() => onChange('all')} title="Everything" text="Server alerts, and every project's deploys, crashes, backups and monitors" />
      <Choice on={value === 'platform'} onSelect={() => onChange('platform')} title="Server alerts only" text="Servers offline, disks, memory, RAID, and Servera's own backups" />
    </div>
  )
}

/**
 * Adding or changing a channel. Each kind says in a few steps where its URL or token comes from;
 * Telegram finds the chat itself. Saving first sends a test message with the settings as typed, so
 * a channel that cannot be reached is not saved by mistake (Save Anyway keeps it regardless).
 */
export function ChannelDialog({
  open,
  onOpenChange,
  channel,
  eventCount,
  platformEvents,
  smtpReady,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The channel to change; none adds one. */
  channel?: NotificationChannel | null
  eventCount: number
  platformEvents: string[]
  smtpReady: boolean
  onSaved: (c: NotificationChannel) => void
}) {
  const editing = !!channel
  const initial: Form = channel
    ? { ...EMPTY, name: channel.name, chatId: channel.chatId ?? '', chatName: channel.chatName ?? '', email: channel.kind === 'email' ? channel.target : '' }
    : EMPTY
  const [kind, setKind] = useState<ChannelKind | null>((channel?.kind as ChannelKind) ?? null)
  const [f, setF] = useState<Form>(initial)
  const initialScope = channel && channel.events.length < eventCount ? 'platform' : 'all'
  const [scope, setScope] = useState<'all' | 'platform'>(initialScope)
  const [secret, setSecret] = useState<string | null>(null)
  const [problem, setProblem] = useState<{ p: ChannelProblem; raw: string } | null>(null)
  const set = (p: Partial<Form>) => {
    setF((x) => ({ ...x, ...p }))
    setProblem(null)
  }

  /** The settings as typed; on Edit, only what changed (an empty secret keeps the saved one). */
  const input = () => {
    const name = f.name.trim() || `${kindLabel(kind!)} alerts`
    const events = scope === 'platform' ? platformEvents : ['*']
    if (!channel) return { ...f, name, events }
    const out: Omit<Parameters<typeof api.updateNotificationChannel>[1], 'kind'> = {}
    if (name !== channel.name) out.name = name
    if (f.url.trim()) out.url = f.url.trim()
    if (f.botToken.trim()) out.botToken = f.botToken.trim()
    if (f.chatId !== initial.chatId || f.chatName !== initial.chatName) Object.assign(out, { chatId: f.chatId, chatName: f.chatName })
    if (f.email !== initial.email) out.email = f.email
    if (scope !== initialScope) out.events = events
    return out
  }
  // checked: the test message went through, so the channel starts out delivered (and a failure from
  // before Edit no longer shows).
  const save = useMutation({
    mutationFn: async (checked: boolean) => {
      if (!channel) return api.createNotificationChannel({ kind: kind!, ...input(), checked })
      return { channel: await api.updateNotificationChannel(channel.id, { ...input(), checked }), secret: undefined }
    },
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => {
      onSaved(r.channel)
      if (r.secret) setSecret(r.secret)
      else close()
    },
    onError: (e) => setProblem({ p: { summary: errorMessage(e) }, raw: '' }),
  })
  // Only settings that reach somewhere are worth a test: a name or scope change saves at once.
  const reaches = !channel || ['url', 'botToken', 'chatId', 'email'].some((k) => k in input())
  const check = useMutation({
    mutationFn: () => api.checkNotificationChannel({ ...input(), ...(channel ? { channelId: channel.id } : { kind: kind! }) }),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => {
      if (r.error) setProblem({ p: r.problem ?? { summary: r.error }, raw: r.error })
      else save.mutate(true)
    },
    onError: (e) => setProblem({ p: { summary: errorMessage(e) }, raw: '' }),
  })

  // The parent mounts a fresh dialog each time it opens, so closing leaves it as it was while it fades.
  const close = () => onOpenChange(false)
  const busy = check.isPending || save.isPending
  const title = secret ? 'Signing secret' : channel ? channel.name : kind ? kindLabel(kind) : 'Where should alerts go?'

  return (
    <DialogRoot open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent
        size="lg"
        title={title}
        description={secret ? 'Shown only now. Check the X-Servera-Signature header of each request with it.' : undefined}
      >
        {secret ? (
          <>
            <CopyField value={secret} label="Copy secret" />
            <DialogFooter>
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </DialogFooter>
          </>
        ) : !kind ? (
          <KindPicker smtpReady={smtpReady} onPick={setKind} />
        ) : (
          <form
            id="channel-form"
            className="flex flex-col gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              if (reaches) check.mutate()
              else save.mutate(false)
            }}
          >
            {kind === 'slack' && !editing && (
              <Steps>
                <>
                  Open <Ext href="https://api.slack.com/apps?new_app=1">your Slack apps</Ext> and create one from scratch
                </>
                <>Under Incoming Webhooks, turn them on and add one for the channel</>
                <>Copy its URL here</>
              </Steps>
            )}
            {kind === 'discord' && !editing && (
              <Steps>
                <>In Discord, open the channel's settings, then Integrations → Webhooks</>
                <>Make a new webhook and Copy Webhook URL</>
                <>Paste it here</>
              </Steps>
            )}
            {(kind === 'slack' || kind === 'discord' || kind === 'webhook') && (
              <Field
                label="URL"
                htmlFor="ch-url"
                hint={editing ? 'Leave empty to keep it' : kind === 'webhook' ? 'Servera POSTs JSON to it, signed with a secret shown once' : undefined}
              >
                <Input
                  id="ch-url"
                  type="url"
                  required={!editing}
                  autoFocus
                  spellCheck={false}
                  placeholder={editing ? channel!.target : kind === 'slack' ? 'https://hooks.slack.com/services/…' : kind === 'discord' ? 'https://discord.com/api/webhooks/…' : 'https://'}
                  value={f.url}
                  onChange={(e) => set({ url: e.target.value })}
                />
              </Field>
            )}
            {kind === 'telegram' && <TelegramFields f={f} set={set} channel={channel ?? null} open={open} />}
            {kind === 'email' && (
              <Field label="Email address" htmlFor="ch-email">
                <Input id="ch-email" type="email" required autoFocus value={f.email} onChange={(e) => set({ email: e.target.value })} />
              </Field>
            )}
            <Field label="Name" htmlFor="ch-name">
              <Input id="ch-name" placeholder={`${kindLabel(kind)} alerts`} value={f.name} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <div className="flex flex-col gap-2">
              <span className="text-body font-medium">What it gets</span>
              <ScopeChoice value={scope} onChange={setScope} />
            </div>
            {problem && <ProblemNote problem={problem.p} raw={problem.raw} />}
          </form>
        )}
        {kind && !secret && (
          <DialogFooter>
            {editing ? (
              <Button variant="ghost" onClick={close}>
                Cancel
              </Button>
            ) : (
              <Button
                variant="ghost"
                onClick={() => {
                  setKind(null)
                  setProblem(null)
                }}
              >
                Back
              </Button>
            )}
            {problem && problem.raw && (
              <Button variant="ghost" disabled={busy} onClick={() => save.mutate(false)}>
                Save Anyway
              </Button>
            )}
            <Button type="submit" form="channel-form" variant="primary" loading={busy}>
              {editing ? 'Save' : 'Add Channel'}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </DialogRoot>
  )
}

function KindPicker({ smtpReady, onPick }: { smtpReady: boolean; onPick: (k: ChannelKind) => void }) {
  return (
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
      {KINDS.map((k, i) => {
        const blocked = k.value === 'email' && !smtpReady
        return (
          <button
            key={k.value}
            type="button"
            autoFocus={i === 0}
            disabled={blocked}
            onClick={() => onPick(k.value)}
            className="flex items-center gap-3 rounded-card px-3.5 py-3 text-left shadow-[inset_0_0_0_1px_var(--border)] transition-colors hover:bg-surface-2 disabled:opacity-50 disabled:hover:bg-transparent"
          >
            <ChannelMark kind={k.value} className="size-5 shrink-0 text-fg-muted" />
            <span className="min-w-0">
              <span className="block text-body font-medium">{k.label}</span>
              <span className="block truncate text-caption text-fg-muted">{blocked ? 'Set up the email server first' : k.note}</span>
            </span>
          </button>
        )
      })}
    </div>
  )
}

/**
 * Telegram: the bot's token, then the chat. Servera asks Telegram which chats the bot is in and lists
 * them, so nobody has to find a chat ID; a typed ID stays possible for a channel or a busy bot.
 */
function TelegramFields({ f, set, channel, open }: { f: Form; set: (p: Partial<Form>) => void; channel: NotificationChannel | null; open: boolean }) {
  const token = f.botToken.trim()
  const byToken = BOT_TOKEN.test(token)
  // On Edit, the saved token answers until a new one is pasted.
  const lookupFor = byToken ? { botToken: token } : channel && !token ? { channelId: channel.id } : null
  const [typing, setTyping] = useState(!!channel?.chatId && !channel.chatName)
  const lookup = useQuery({
    queryKey: keys.telegramLookup(lookupFor?.botToken ?? '', lookupFor?.channelId),
    queryFn: () => api.telegramLookup(lookupFor!),
    enabled: open && !!lookupFor,
    // While the list is shown, look again every few seconds: a message to the bot shows up by itself.
    refetchInterval: (q) => (q.state.data?.bot && !q.state.data.listUnavailable && !typing ? 3000 : false),
  })
  const d = lookup.data
  const bot = d?.bot
  const chats = d?.chats ?? []
  const tokenProblem = token && !byToken ? { summary: 'This is not a bot token', fix: 'It looks like 123456789:AAH…' } : d?.problem
  // A chat picked before (on Edit) stays on the list even when Telegram no longer mentions it.
  const shown: TelegramChat[] =
    f.chatId && f.chatName && !chats.some((c) => c.id === f.chatId) ? [{ id: f.chatId, title: f.chatName, type: 'group' }, ...chats] : chats

  return (
    <>
      {!channel && !bot && (
        <Steps>
          <>
            In Telegram, open <Ext href="https://t.me/BotFather">@BotFather</Ext> and send <code className="font-mono text-fg">/newbot</code>
          </>
          <>Give the bot a name; BotFather replies with its token</>
          <>Paste the token here</>
        </Steps>
      )}
      <Field
        label="Bot token"
        htmlFor="ch-bot"
        error={token && tokenProblem ? `${tokenProblem.summary}. ${tokenProblem.fix ?? ''}` : undefined}
        hint={channel && !token ? 'Leave empty to keep it' : undefined}
      >
        <div className="relative">
          <Input
            id="ch-bot"
            required={!channel}
            autoFocus
            spellCheck={false}
            autoComplete="off"
            placeholder={channel ? 'Unchanged' : '123456789:AAH…'}
            aria-invalid={!!(token && tokenProblem)}
            value={f.botToken}
            onChange={(e) => set({ botToken: e.target.value, ...(channel ? {} : { chatId: '', chatName: '' }) })}
            className={cn(bot && 'pr-52')}
          />
          {lookup.isFetching && !bot && <Spinner className="absolute top-2.5 right-3 text-fg-subtle" />}
          {bot && (
            <span className="pointer-events-none absolute top-1/2 right-3 flex max-w-48 -translate-y-1/2 items-center gap-1.5 text-caption text-success">
              <Check className="size-3.5 shrink-0" aria-hidden />
              <span className="truncate">@{bot.username}</span>
            </span>
          )}
        </div>
      </Field>

      {bot && (
        <div className="flex flex-col gap-2">
          <div className="flex items-baseline justify-between gap-3">
            <span className="text-body font-medium">Chat</span>
            {!d?.listUnavailable && (
              <button type="button" onClick={() => setTyping((t) => !t)} className="text-caption text-fg-muted hover:text-fg">
                {typing ? 'Pick from the list' : 'Enter an ID'}
              </button>
            )}
          </div>
          {typing || d?.listUnavailable ? (
            <>
              <Input
                aria-label="Chat ID"
                required
                spellCheck={false}
                placeholder="-1001234567890"
                value={f.chatId}
                onChange={(e) => set({ chatId: e.target.value.trim(), chatName: '' })}
              />
              <p className="text-xs text-fg-subtle">
                {d?.listUnavailable
                  ? 'This bot hands its messages to another program, so its chats cannot be listed. Enter the chat’s ID.'
                  : 'A number such as -1001234567890, or a public channel’s @name'}
              </p>
            </>
          ) : (
            <>
              {shown.length > 0 && (
                <ul role="radiogroup" aria-label="Chat" className={cn(listClass, 'mx-0 overflow-hidden rounded-card shadow-[inset_0_0_0_1px_var(--border)]')}>
                  {shown.map((c) => (
                    <li key={c.id}>
                      <ChatOption chat={c} on={f.chatId === c.id} onSelect={() => set({ chatId: c.id, chatName: c.title })} />
                    </li>
                  ))}
                </ul>
              )}
              <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-caption text-fg-muted">
                {shown.length === 0 && (
                  <span className="flex items-center gap-2">
                    <Spinner className="size-3.5" />
                    Waiting for the bot to get a message
                  </span>
                )}
                <Ext href={`https://t.me/${bot.username}?start=servera`}>Message @{bot.username}</Ext>
                <Ext href={`https://t.me/${bot.username}?startgroup=servera`}>Add it to a group</Ext>
              </div>
              {/* Required, so the form says so when nothing is picked. */}
              <input tabIndex={-1} aria-hidden required value={f.chatId} onChange={() => {}} className="sr-only" />
            </>
          )}
        </div>
      )}
    </>
  )
}

function ChatOption({ chat, on, onSelect }: { chat: TelegramChat; on: boolean; onSelect: () => void }) {
  const Icon = chat.type === 'private' ? User : chat.type === 'channel' ? Megaphone : Users
  const kind = chat.type === 'private' ? 'Direct message' : chat.type === 'channel' ? 'Channel' : 'Group'
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      onClick={onSelect}
      className={cn('flex w-full items-center gap-3 px-3.5 py-2.5 text-left transition-colors', on ? 'bg-accent-soft' : 'hover:bg-surface-2')}
    >
      <Icon className="size-4 shrink-0 text-fg-muted" aria-hidden />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-body font-medium">{chat.title || chat.id}</span>
        <span className="block truncate text-caption text-fg-muted">{kind}</span>
      </span>
      {on && <Check className="size-4 shrink-0 text-accent" aria-hidden />}
    </button>
  )
}
