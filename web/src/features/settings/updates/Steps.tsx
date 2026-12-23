import type { ReactNode } from 'react'
import { Dot, Group, Row } from '@/components/Pane'
import { DrawnCheck } from '@/components/ui/DoneButton'
import type { UpgradeInfo, VersionInfo } from '@/lib/types'
import { lagging, laggingWhy, leftBehind, type Phase } from '@/lib/upgrade'

export type StepState = 'done' | 'now' | 'later' | 'failed'

const names: Record<Phase, string> = { download: 'Download', backup: 'Back up', restart: 'Restart', servers: 'Other servers' }

/** An upgrade from the click until every server runs the new version, one row a step (ADR 0070). */
export function UpgradeSteps({ u, phase, others }: { u: UpgradeInfo; phase: Phase; others: number }) {
  const order: Phase[] = others > 0 ? ['download', 'backup', 'restart', 'servers'] : ['download', 'backup', 'restart']
  // Without another server, Servera answering on the new version ends the last step.
  const at = order.includes(phase) ? order.indexOf(phase) : order.length
  const left = leftBehind(u)
  return (
    <Group>
      {order.map((p, i) => (
        <Step
          key={p}
          state={i < at ? 'done' : i === at ? 'now' : 'later'}
          value={p === 'servers' && at === i ? `${Math.min(others, u.nodesDone.length + 1)} of ${others}` : undefined}
          why={p === 'servers' && at === i ? left?.why : undefined}
          tone={left?.tone}
        >
          {names[p]}
        </Step>
      ))}
    </Group>
  )
}

/** The other servers by themselves, one after the other. One that is offline is passed over. */
export function ServerSteps({ v, u }: { v: VersionInfo; u: UpgradeInfo }) {
  const steps = new Map<string, StepState>()
  for (const n of u.nodesDone) steps.set(n.node, n.ok ? 'done' : 'failed')
  for (const n of lagging(v, u)) {
    if (!n.online) steps.set(n.name, 'later')
    else if (!steps.has(n.name)) steps.set(n.name, n.name === u.nodesCurrent ? 'now' : 'later')
  }
  return (
    <Group>
      {[...steps].map(([name, state]) => (
        <Step key={name} state={state} value={u.nodes.some((n) => n.name === name && !n.online) ? 'Offline' : undefined} why={state === 'failed' ? laggingWhy(u, name) : undefined}>
          {name}
        </Step>
      ))}
    </Group>
  )
}

const says: Record<StepState, string> = { done: 'Done', now: 'Under way', later: 'Not started', failed: 'Failed' }

export function Step({ state, value, note, why, tone = 'danger', children }: { state: StepState; value?: string; note?: string; why?: string; tone?: 'warning' | 'danger'; children: ReactNode }) {
  return (
    <Row
      lead={
        <span role="img" aria-label={says[state]} className="flex w-4 justify-center">
          {state === 'done' ? (
            <DrawnCheck className="size-4 text-success" />
          ) : (
            <Dot tone={state === 'now' ? 'warning' : state === 'failed' ? 'danger' : 'neutral'} className={state === 'now' ? 'animate-pulse-dot' : state === 'later' ? 'opacity-50' : ''} />
          )}
        </span>
      }
      title={<span className={state === 'later' ? 'text-fg-muted' : undefined}>{children}</span>}
      value={value}
      note={why ?? note}
      tone={why ? tone : undefined}
    />
  )
}
