import { useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { TelegramChat, TelegramLookup, UUID } from '@/lib/types'
import { inOneLine } from './kinds'

export type Lookup = UseQueryResult<TelegramLookup>

// What a bot's token looks like (123456789:AAH…); anything else is not looked up.
const TOKEN = /^\d{3,20}:[A-Za-z0-9_-]{20,}$/
const NOT_A_TOKEN = 'This is not a bot token. It looks like 123456789:AAH…'

/**
 * Who a bot is and which chats it can write to: by a token as typed, or else by the one a saved
 * channel has. While the chats are shown Telegram is asked again and again, so that a message to
 * the bot turns up by itself.
 */
export function useBot(token: string, channelId: UUID | undefined, watching: boolean): Lookup {
  const qc = useQueryClient()
  const typed = token.trim()
  const by = TOKEN.test(typed) ? { botToken: typed } : channelId && !typed ? { channelId } : null
  const queryKey = keys.telegramLookup(by?.botToken ?? '', by?.channelId)
  return useQuery({
    queryKey,
    queryFn: async () => {
      const now = await api.telegramLookup(by!)
      // Telegram did not say this once: what it said before still stands.
      const before = now.bot && now.problem && qc.getQueryData<TelegramLookup>(queryKey)
      return before && before.bot ? before : now
    },
    enabled: !!by,
    refetchInterval: (q) => (watching && q.state.data?.bot && !q.state.data.listUnavailable ? 3000 : false),
  })
}

/** What is wrong with a token: Telegram's own word on it, or that it cannot be one. */
export function tokenProblem(token: string, asked: boolean, lookup: Lookup): string | undefined {
  if (token.trim() && !TOKEN.test(token.trim())) return asked ? NOT_A_TOKEN : undefined
  if (lookup.isError) return errorMessage(lookup.error)
  return lookup.data?.problem && !lookup.data.bot ? inOneLine(lookup.data.problem) : undefined
}

/**
 * The chat a channel writes to: the one that was picked, the one it has, the one that turned up
 * while this was open, or the only one there is. An ID can be typed instead.
 */
export function useChat(found: TelegramChat[], current?: { id: string; title: string }) {
  const [before] = useState(() => found.map((c) => c.id))
  const [picked, pick] = useState<{ id: string; title: string } | null>(null)
  const [typed, type] = useState<string | null>(current && !current.title ? current.id : null)
  const arrived = found.find((c) => !before.includes(c.id))
  const chat = picked ?? current ?? arrived ?? (found.length === 1 ? found[0] : null)
  return { chat: typed === null ? chat : { id: typed.trim(), title: '' }, pick, typed, type }
}
