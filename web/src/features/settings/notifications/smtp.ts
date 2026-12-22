import type { NotificationChannel } from '@/lib/types'

export type Security = 'starttls' | 'tls' | 'none'

/** How a mail server is encrypted on a port, as is the custom: from the start on 465, once asked on the others. */
export const securityFor = (port: string): Security => (port.trim() === '465' ? 'tls' : 'starttls')

/** Why the email server cannot go yet: the channels that would fall silent with it. */
export function stillSends(channels: ReadonlyArray<Pick<NotificationChannel, 'kind' | 'name'>>): string | undefined {
  const names = channels.filter((c) => c.kind === 'email').map((c) => c.name)
  if (names.length === 0) return undefined
  return names.length === 1 ? `${names[0]} sends its emails through it. Delete that channel first.` : `${new Intl.ListFormat('en-GB').format(names)} send their emails through it. Delete those channels first.`
}
