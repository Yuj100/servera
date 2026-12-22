import { Check, Circle, LoaderCircle, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Confetti } from '@/components/ui/Confetti'
import { cn } from '@/lib/cn'
import type { UpgradeInfo } from '@/lib/types'
import { phaseOf, type Phase, type Upgraded } from '@/lib/upgrade'

/**
 * The one-click upgrade (ADR 0070), as the person watching it sees it: one list of steps from the
 * click until every server runs the new version, calm while Servera restarts, and a short
 * celebration at the end, drawn by the new version's own dashboard.
 */

export function UpgradeProgress({ u, restarting, target, others }: { u: UpgradeInfo | undefined; restarting: boolean; target: string; others: number }) {
  const phase = phaseOf(u, restarting, target)
  const order: Phase[] = others > 0 ? ['download', 'backup', 'restart', 'servers'] : ['download', 'backup', 'restart']
  // With no other server, Servera answering on the new version is the last step done.
  const at = phase === 'servers' && others === 0 ? order.length : order.indexOf(phase)
  const doneServers = u?.nodesDone.filter((n) => n.ok).length ?? 0
  const failedServer = u?.nodesDone.find((n) => !n.ok)
  const labels: Record<Phase, [active: string, done: string]> = {
    download: [`Downloading ${target}`, `Downloaded ${target}`],
    backup: ['Backing up the database', 'Backed up the database'],
    restart: ['Restarting Servera', `Servera runs ${target}`],
    servers: [
      `Upgrading the other ${others === 1 ? 'server' : 'servers'} · ${doneServers} of ${others}`,
      `${others === 1 ? 'The other server runs' : `The ${others} other servers run`} ${target}`,
    ],
  }
  // Each step fills its share of the bar; the one under way creeps toward the next.
  const share = 100 / order.length
  const servers = phase === 'servers' && others > 0 ? doneServers / others : 0
  const width = Math.min(98, at * share + share * (phase === 'servers' ? 0.15 + servers * 0.8 : 0.55))

  return (
    <section aria-label="Upgrade progress" aria-live="polite" className="animate-rise">
      <p className="text-title font-semibold tracking-[-0.01em]">Upgrading to {target}</p>
      <p className="mt-1 text-body text-fg-muted">
        {phase === 'restart'
          ? 'Servera is restarting on the new version: a few seconds. This page waits for it; apps keep running.'
          : 'You can leave this page: the upgrade carries on, and Projects shows how it ended.'}
      </p>
      <div className="mt-6 h-1 overflow-hidden rounded-full bg-surface-3" role="progressbar" aria-valuenow={Math.round(width)} aria-valuemin={0} aria-valuemax={100}>
        <div className="h-full rounded-full bg-accent transition-[width] duration-travel" style={{ width: `${width}%` }} />
      </div>
      <ol className="mt-5 flex flex-col gap-3">
        {order.map((p, i) => {
          const state = i < at ? 'done' : i === at ? (p === 'servers' && failedServer ? 'failed' : 'active') : 'todo'
          return (
            <li key={p} className={cn('flex items-center gap-3 text-body transition-colors', state === 'todo' ? 'text-fg-subtle' : 'text-fg')}>
              {state === 'done' ? (
                <Check aria-hidden className="size-[18px] shrink-0 animate-pop text-success" strokeWidth={2.5} />
              ) : state === 'active' ? (
                <LoaderCircle aria-hidden className="size-[18px] shrink-0 animate-spin text-accent" />
              ) : state === 'failed' ? (
                <X aria-hidden className="size-[18px] shrink-0 text-danger" strokeWidth={2.5} />
              ) : (
                <Circle aria-hidden className="size-[18px] shrink-0" strokeWidth={1.5} />
              )}
              <span className={cn(state === 'active' && 'font-medium')}>
                {state === 'failed' ? `${failedServer?.node} did not upgrade: ${failedServer?.detail}` : labels[p][state === 'done' ? 1 : 0]}
              </span>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

const duration = (s: number) => (s < 90 ? `${s} s` : `${Math.round(s / 60)} min`)

export function UpgradeCelebration({ done, onNotes }: { done: Upgraded; onNotes: () => void }) {
  const [burst, setBurst] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setBurst(true), 380) // once the mark is drawn
    return () => clearTimeout(t)
  }, [])
  const facts = [
    done.from ? `${done.from} → ${done.to}` : done.to,
    done.servers > 1 ? `${done.servers} servers` : null,
    done.seconds ? duration(done.seconds * 1000) : null,
  ].filter(Boolean)
  return (
    <section aria-label="Upgraded" aria-live="polite" className="flex flex-col items-center py-6 text-center">
      <span className="relative flex size-16 items-center justify-center">
        <svg viewBox="0 0 48 48" className="size-14 text-success" fill="none" stroke="currentColor" strokeWidth={2.5} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <circle cx="24" cy="24" r="21" pathLength={1} strokeDasharray={1} className="animate-check-draw [animation-duration:520ms]" />
          <path d="M15 24.5l6 6 12-13" pathLength={1} strokeDasharray={1} className="animate-check-draw [animation-delay:380ms]" />
        </svg>
        {burst && <Confetti />}
      </span>
      <p className="mt-4 animate-rise [animation-fill-mode:both] text-title font-semibold tracking-[-0.01em] [animation-delay:200ms]">Servera is on {done.to}</p>
      <p className="mt-1 animate-rise [animation-fill-mode:both] text-body text-fg-muted [animation-delay:280ms]">{facts.join(' · ')}</p>
      <div className="mt-5 animate-rise [animation-fill-mode:both] [animation-delay:360ms]">
        <Button onClick={onNotes}>What’s New</Button>
      </div>
    </section>
  )
}
