import { useState } from 'react'
import { Dot } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogFooter } from '@/components/ui/Dialog'
import { Form, Wanted } from '@/components/ui/Form'
import { Field, Input } from '@/components/ui/Input'
import { OptionList } from '@/components/ui/PickList'
import { Ext, Steps } from '@/components/ui/Steps'
import type { TelegramChat } from '@/lib/types'
import { inOneLine } from './kinds'
import { tokenProblem, type Lookup, type useChat } from './useTelegram'

/** The bot's token. Once Telegram knows it, the dialog goes on by itself. */
export function BotForm({ token, onToken, lookup, onBack, onContinue }: { token: string; onToken: (v: string) => void; lookup: Lookup; onBack: () => void; onContinue: () => void }) {
  const [asked, setAsked] = useState(false)
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => {
        setAsked(true)
        if (lookup.data?.bot) onContinue()
        else if (lookup.data || lookup.isError) void lookup.refetch()
      }}
    >
      <Steps>
        <>
          Message <Ext href="https://t.me/BotFather">@BotFather</Ext> in Telegram and send /newbot
        </>
        <>Give the bot a name and a username</>
        <>Copy the token it answers with</>
      </Steps>
      <TokenField token={token} onToken={onToken} error={tokenProblem(token, asked, lookup)} onAsked={() => setAsked(true)} />
      <DialogFooter>
        <Button onClick={onBack}>Back</Button>
        <Button type="submit" variant="primary" loading={lookup.isFetching && !lookup.data?.bot}>
          Continue
        </Button>
      </DialogFooter>
    </Form>
  )
}

/** The token of a saved channel, which is only typed when it changed. */
export function NewToken({ token, onToken, lookup }: { token: string; onToken: (v: string) => void; lookup: Lookup }) {
  const [asked, setAsked] = useState(false)
  return <TokenField saved token={token} onToken={onToken} error={tokenProblem(token, asked, lookup)} onAsked={() => setAsked(true)} />
}

function TokenField({ token, onToken, saved, error, onAsked }: { token: string; onToken: (v: string) => void; saved?: boolean; error?: string; onAsked: () => void }) {
  return (
    <Field label="Bot token" htmlFor="channel-bot" error={error} wants={!saved && !token.trim() && 'Paste the token'}>
      <Input
        id="channel-bot"
        type="password"
        autoComplete="off"
        spellCheck={false}
        placeholder={saved ? 'Unchanged' : '123456789:AAH…'}
        aria-invalid={!!error}
        value={token}
        // A pasted one is whole: what is wrong with it can be said at once.
        onPaste={onAsked}
        onChange={(e) => onToken(e.target.value)}
      />
    </Field>
  )
}

const TYPE: Record<TelegramChat['type'], string> = { private: 'Direct message', group: 'Group', supergroup: 'Group', channel: 'Channel' }
const link = 'font-medium text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg'

/** The chats the bot is in, and the ways into another one. */
export function Chats({ label, lookup, choice, current }: { /** Shown over the list, where the dialog asks for more than the chat. */ label?: string; lookup: Lookup; choice: ReturnType<typeof useChat>; current?: { id: string; title: string } }) {
  const { chat, pick, typed, type } = choice
  const d = lookup.data
  const bot = d?.bot
  // The chat a channel has stays on the list, even when Telegram does not mention it any more.
  const found = d?.chats ?? []
  const chats = current?.title && !found.some((c) => c.id === current.id) ? [{ ...current, type: undefined }, ...found] : found
  // Another program reads the bot's messages, or Telegram would not say.
  const unlisted = !!bot && (!!d?.listUnavailable || !!d?.problem)

  if (typed !== null || unlisted)
    return (
      <div className="flex flex-col gap-3">
        {unlisted && <p className="text-body text-fg-muted">{d?.problem ? inOneLine(d.problem) : 'Another program reads this bot’s messages, so its chats cannot be listed.'}</p>}
        <Field label="Chat ID" htmlFor="channel-chat" wants={!chat?.id && 'Enter an ID'} hint="A number such as -1001234567890, or a public channel’s @name.">
          <Input
            id="channel-chat"
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="none"
            // The words that asked for it are gone: what is typed goes here.
            autoFocus={typed === ''}
            value={typed ?? current?.id ?? ''}
            onChange={(e) => type(e.target.value)}
          />
        </Field>
        {!unlisted && (
          <button type="button" className={`self-start text-body ${link}`} onClick={() => type(null)}>
            Choose from List
          </button>
        )}
      </div>
    )
  return (
    <div className="flex flex-col gap-3">
      {label && (
        <p aria-hidden className="-mb-2 text-body font-medium">
          {label}
        </p>
      )}
      <Wanted wants={!!bot && !chat?.id && (chats.length > 0 ? 'Choose a chat' : 'Send the bot a message first')}>
        {chats.length > 0 ? (
          <OptionList
            label="Chat"
            value={chat?.id}
            onChange={(id) => pick(chats.find((c) => c.id === id) ?? null)}
            options={chats.map((c) => ({ value: c.id, title: c.title || c.id, kind: c.type && TYPE[c.type] }))}
          />
        ) : (
          bot && (
            <p role="status" className="flex min-h-11 items-center gap-2.5 text-body">
              <Dot tone="warning" className="animate-pulse-dot" />
              Waiting for a message to @{bot.username}
            </p>
          )
        )}
      </Wanted>
      {bot && (
        <p className="text-body text-fg-muted">
          {chats.length > 0 && 'Not here? '}
          <Ext href={`https://t.me/${bot.username}?start=servera`}>Message it</Ext>, <Ext href={`https://t.me/${bot.username}?startgroup=servera`}>add it to a group</Ext> or{' '}
          <button type="button" className={link} onClick={() => type('')}>
            enter an ID
          </button>
          .
        </p>
      )}
    </div>
  )
}
