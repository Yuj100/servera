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

/** Under the buttons: which token asks (its name is certain, the agent's is what it says of itself), and until when. */
export function askedLine(a: Approval, now = Date.now()): string {
  const by = `Asked ${relativeTime(a.createdAt, now)} with the token “${a.token}”.`
  const end = `Without an answer it is refused at ${clockTime(a.expiresAt, { seconds: false })}.`
  return a.canAnswer ? `${by} ${end}` : `Your role here cannot answer this. ${by} ${end}`
}

/** What an answer means; `here` when it was given on this page a moment ago. */
export function outcomeOf(a: Approval, here: boolean, now = Date.now()): string {
  const by = here || !a.decidedBy ? '' : ` ${a.decidedBy} answered${a.decidedOn ? ` on ${a.decidedOn}` : ''}, ${relativeTime(a.decidedAt, now)}.`
  switch (a.state) {
    case 'waiting':
      return ''
    case 'allowed':
      return (a.forMinutes ? `${a.asker} can work in this database until ${clockTime(a.expiresAt, { seconds: false })}.` : `${a.asker} goes on by itself.`) + by
    case 'refused':
      return `${a.asker} is told to stop.` + by
    // Its ten minutes were over, or its token was revoked before.
    case 'expired':
      return 'So it was refused. Nothing was changed.'
  }
}
