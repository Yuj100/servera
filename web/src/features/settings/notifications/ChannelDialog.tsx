import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { Field, Input } from '@/components/ui/Input'
import { Pick, PickList } from '@/components/ui/PickList'
import { Ext, Steps } from '@/components/ui/Steps'
import { keys, meQuery } from '@/lib/queries'
import type { NotificationChannel, NotificationSettings } from '@/lib/types'
import { ChannelForm } from './ChannelForm'
import { ChannelMark } from './ChannelMark'
import { KINDS, type ChannelKind } from './kinds'
import { SmtpForm } from './SmtpForm'
import { BotForm, Chats, NewToken } from './Telegram'
import { useBot, useChat, type Lookup } from './useTelegram'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  settings: NotificationSettings
  /** Told once the dialog has closed, so that the row can be seen to change. */
  onSaved: (c: NotificationChannel) => void
}

/** Adding a channel: which kind, then only what that kind needs and where that is found. */
export function AddChannel({ open, onOpenChange, settings, onSaved }: Props) {
  const qc = useQueryClient()
  const [step, setStep] = useState<'pick' | 'server' | ChannelKind>('pick')
  // A bot is asked for first, then its chat: known, it goes on by itself, unless this token was gone back to.
  const [token, setToken] = useState('')
  const [backTo, setBackTo] = useState('')
  const [made, setMade] = useState<{ channel: NotificationChannel; secret: string } | null>(null)
  const lookup = useBot(step === 'telegram' ? token : '', undefined, open && backTo !== token)
  const bot = lookup.data?.bot
  const at = made ? 'secret' : step === 'telegram' && bot && backTo !== token ? 'chat' : step

  const close = () => {
    onOpenChange(false)
    if (made) onSaved(made.channel)
  }
  const form = {
    settings,
    backLabel: 'Back',
    onBack: () => setStep('pick'),
    onSaved: (channel: NotificationChannel, secret?: string) => {
      if (secret) return setMade({ channel, secret })
      onOpenChange(false)
      onSaved(channel)
    },
  }
  const head: { title: string; description?: string } = {
    pick: { title: 'Add a channel' },
    slack: { title: 'Connect Slack' },
    discord: { title: 'Connect Discord' },
    telegram: { title: 'Connect Telegram' },
    chat: { title: `Where should @${bot?.username} write?` },
    server: { title: 'Set up the email server', description: 'Servera needs one to send emails.' },
    email: { title: 'Add an email address' },
    webhook: { title: 'Add a webhook' },
    // Added without a test ("Add Anyway"), nothing arrived yet.
    secret: { title: 'Copy the signing secret', description: `${made?.channel.lastDeliveryAt ? 'The test arrived. ' : ''}Each request’s X-Servera-Signature is made with this secret, which is not shown again.` },
  }[at]

  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent title={<span className="break-words">{head.title}</span>} description={head.description}>
        <DialogStep step={at}>
          {made ? (
            <>
              <CopyField value={made.secret} label="Copy secret" />
              <DialogFooter>
                <Button variant="primary" onClick={close}>
                  Done
                </Button>
              </DialogFooter>
            </>
          ) : at === 'pick' ? (
            <div className="-mb-2">
              <PickList label="Kinds of channel">
                {KINDS.map(({ kind, label }) => (
                  <Pick key={kind} mark={<ChannelMark kind={kind} />} title={label} onPress={() => setStep(kind === 'email' && !settings.smtp.configured ? 'server' : kind)} />
                ))}
              </PickList>
            </div>
          ) : at === 'server' ? (
            <SmtpForm
              smtp={settings.smtp}
              backLabel="Back"
              onBack={form.onBack}
              onSaved={() => {
                void qc.invalidateQueries({ queryKey: keys.notifications })
                setStep('email')
              }}
            />
          ) : at === 'telegram' ? (
            <BotForm
              token={token}
              onToken={(t) => {
                setToken(t)
                setBackTo('')
              }}
              lookup={lookup}
              onBack={form.onBack}
              onContinue={() => setBackTo('')}
            />
          ) : at === 'chat' ? (
            <ChatForm {...form} token={token.trim()} lookup={lookup} onBack={() => setBackTo(token)} />
          ) : at === 'email' ? (
            <EmailForm {...form} />
          ) : (
            <UrlForm {...form} kind={at as UrlKind} />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

interface FormProps {
  settings: NotificationSettings
  /** The one being changed; without it, one is added. */
  channel?: NotificationChannel
  backLabel: string
  onBack: () => void
  onSaved: (channel: NotificationChannel, secret?: string) => void
}

type UrlKind = 'slack' | 'discord' | 'webhook'

/** A Slack app that does nothing but post here: making it from this asks for the channel by itself. */
const SLACK_APP =
  'https://api.slack.com/apps?new_app=1&manifest_json=' +
  encodeURIComponent(
    JSON.stringify({
      display_information: { name: 'Servera', description: 'Tells you when something on your servers fails' },
      features: { bot_user: { display_name: 'Servera' } },
      oauth_config: { scopes: { bot: ['incoming-webhook'] } },
    }),
  )

/** Slack, Discord and any receiver of one's own: a URL to post to. */
function UrlForm({ kind, channel, ...form }: FormProps & { kind: UrlKind }) {
  const [url, setUrl] = useState('')
  const typed = url.trim()
  return (
    <ChannelForm {...form} kind={kind} channel={channel} target={typed ? { url: typed } : {}} ready={!!typed || !!channel}>
      {!channel && kind === 'slack' && (
        <Steps>
          <>
            <Ext href={SLACK_APP}>Create the app</Ext> in your Slack workspace
          </>
          <>Install it, and choose the channel</>
          <>Copy the URL under Incoming Webhooks</>
        </Steps>
      )}
      {!channel && kind === 'discord' && (
        <Steps>
          <>Open the channel’s settings in Discord, then Integrations</>
          <>Make a webhook there and copy its URL</>
        </Steps>
      )}
      <Field label={kind === 'webhook' ? 'URL' : 'Webhook URL'} htmlFor="channel-url" hint={channel && kind === 'webhook' ? 'Leave empty to keep it' : undefined}>
        <Input
          id="channel-url"
          type="url"
          spellCheck={false}
          autoComplete="off"
          placeholder={
            !channel
              ? { slack: 'https://hooks.slack.com/services/…', discord: 'https://discord.com/api/webhooks/…', webhook: 'https://example.com/alerts' }[kind]
              : kind === 'webhook'
                ? channel.target
                : 'Unchanged'
          }
          value={url}
          onChange={(e) => setUrl(e.target.value)}
        />
      </Field>
    </ChannelForm>
  )
}

function EmailForm({ channel, ...form }: FormProps) {
  const me = useQuery(meQuery).data?.user.email ?? ''
  const mine = form.settings.channels.some((c) => c.kind === 'email' && c.target === me) ? '' : me
  const [typed, setTyped] = useState<string | null>(null)
  const email = typed ?? (channel ? channel.target : mine)
  const to = email.trim()
  return (
    <ChannelForm {...form} kind="email" channel={channel} target={to !== channel?.target ? { email: to } : {}} ready={to.includes('@')}>
      <Field label="Email Address" htmlFor="channel-email">
        <Input id="channel-email" type="email" autoComplete="off" value={email} onChange={(e) => setTyped(e.target.value)} />
      </Field>
    </ChannelForm>
  )
}

/** Where a new bot writes. */
function ChatForm({ token, lookup, ...form }: FormProps & { token: string; lookup: Lookup }) {
  const choice = useChat(lookup.data?.chats ?? [])
  const { chat } = choice
  return (
    <ChannelForm {...form} kind="telegram" target={{ botToken: token, chatId: chat?.id ?? '', chatName: chat?.title ?? '' }} ready={!!chat?.id}>
      <Chats lookup={lookup} choice={choice} />
    </ChannelForm>
  )
}

/** A saved bot's chat, and its token when that changed. */
function TelegramForm({ channel, ...form }: FormProps & { channel: NotificationChannel }) {
  const [token, setToken] = useState('')
  const lookup = useBot(token, channel.id, true)
  const has = { id: channel.chatId ?? '', title: channel.chatName ?? '' }
  const choice = useChat(lookup.data?.chats ?? [], has)
  const { chat } = choice
  const moved = chat && (chat.id !== has.id || chat.title !== has.title)
  return (
    <ChannelForm
      {...form}
      kind="telegram"
      channel={channel}
      target={{ ...(token.trim() && { botToken: token.trim() }), ...(moved && { chatId: chat.id, chatName: chat.title }) }}
      ready={!!chat?.id && (!token.trim() || !!lookup.data?.bot)}
    >
      <NewToken token={token} onToken={setToken} lookup={lookup} />
      <Chats label="Chat" lookup={lookup} choice={choice} current={has} />
    </ChannelForm>
  )
}

/** Changing a channel. */
export function EditChannel({ channel, open, onOpenChange, settings, onSaved }: Props & { channel: NotificationChannel }) {
  const form = {
    channel,
    settings,
    backLabel: 'Cancel',
    onBack: () => onOpenChange(false),
    onSaved: (c: NotificationChannel) => {
      onOpenChange(false)
      onSaved(c)
    },
  }
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Edit channel">
        {channel.kind === 'telegram' ? <TelegramForm {...form} /> : channel.kind === 'email' ? <EmailForm {...form} /> : <UrlForm {...form} kind={channel.kind} />}
      </DialogContent>
    </DialogRoot>
  )
}
