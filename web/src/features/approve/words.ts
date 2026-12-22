import { clockTime, relativeTime } from '@/lib/format'
import type { components } from '@/lib/openapi.gen'

export type Approval = components['schemas']['Approval']

/** The question, and what became of it: the title of the page. */
export function titleOf(a: Approval): string {
  switch (a.state) {
    case 'waiting':
      return `${a.asker} wants to ${a.what}`
    case 'allowed':
      return 'Allowed'
    case 'refused':
      return 'Not Allowed'
    case 'expired':
      return 'Nobody Answered'
  }
}

/** The yes says how much it is for. */
export const allowLabel = (a: Approval) => (a.forMinutes ? 'Allow for an Hour' : 'Allow Once')

/** Under the buttons, a line each: which token asks (its name is certain, the agent's is what it says of itself), and until when. */
export const askedLines = (a: Approval, now = Date.now()): string[] => [
  ...(a.canAnswer ? [] : ['Your role here cannot answer this']),
  `Token “${a.token}” · ${relativeTime(a.createdAt, now)}`,
  `Without an answer it is refused at ${clockTime(a.expiresAt, { seconds: false })}`,
]

/** What an answer means; `here` when it was given on this page a moment ago. */
export function outcomeOf(a: Approval, here: boolean, now = Date.now()): string {
  const wanted = `${a.asker} wanted to ${a.what}.`
  // Its ten minutes were over, or its token was revoked before.
  if (a.state === 'expired') return `${wanted} It was refused, and nothing was changed.`
  // Opened later, or answered elsewhere: what it was about, and who answered.
  if (!here) return `${wanted} ${a.decidedBy || 'Someone'} answered${a.decidedOn ? ` on ${a.decidedOn}` : ''}, ${relativeTime(a.decidedAt, now)}.`
  if (a.state === 'refused') return `${a.asker} is told to stop.`
  return a.forMinutes ? `${a.asker} can work in this database until ${clockTime(a.expiresAt, { seconds: false })}.` : `${a.asker} goes on by itself.`
}
