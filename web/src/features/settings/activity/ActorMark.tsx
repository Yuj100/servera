import { KeyRound } from 'lucide-react'
import { Mark } from '@/app/Logo'
import { Initials } from '@/components/Pane'
import { AgentMark } from '@/features/agents/AgentMark'
import { agentNamed } from '@/features/agents/agents'
import type { AuditActor } from '@/lib/types'

/** Who did it at a glance: a person's picture, an agent's own mark, a key, or Servera's. */
export function ActorMark({ actor }: { actor: AuditActor }) {
  const agent = actor.kind === 'token' ? agentNamed(`${actor.agent ?? ''} ${actor.token ?? ''}`) : undefined
  return (
    <span aria-hidden className="flex size-8 shrink-0 items-center justify-center text-fg-muted">
      {actor.kind === 'system' ? (
        <Mark className="size-6 text-fg" />
      ) : agent ? (
        <AgentMark id={agent.id} className="size-6" />
      ) : actor.kind === 'token' ? (
        <KeyRound className="size-5" />
      ) : (
        <Initials name={actor.name || actor.email || '?'} src={actor.avatar} className="size-8" />
      )}
    </span>
  )
}
