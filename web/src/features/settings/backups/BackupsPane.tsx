import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cloud, CloudOff } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, bytes, relativeTime } from '@/lib/format'
import { useFlash, useFresh } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { BackupOverview, ControlPlaneBackup } from '@/lib/types'
import { Destination } from './Destination'
import { RecoveryKit } from './RecoveryKit'
import { Section, listClass } from '@/components/OldPane'

/** Settings → Backups: is everything copied off this server, where to, the kit, Servera's own database. */
export function BackupsPane() {
  const overview = useQuery({ queryKey: keys.backupOverview, queryFn: api.backupOverview })
  return (
    <div className="flex flex-col gap-10">
      {overview.isPending ? (
        <SkeletonRows rows={2} />
      ) : overview.isError ? (
        <ErrorState message={errorMessage(overview.error)} onRetry={() => void overview.refetch()} />
      ) : (
        <Status o={overview.data} />
      )}
      <Section
        title="Off-site copy"
        info="Every backup, the Postgres WAL and bucket contents are encrypted on this server with the recovery key, then copied to the destination. The recovery kit holds that key, where Servera's secret key is and how to restore: keep it off this server, since if the server is lost it is the way back."
      >
        <div className="-mt-3 flex flex-col">
          <Destination />
          <RecoveryKit />
        </div>
      </Section>
      <ServeraDatabase />
    </div>
  )
}


/** One line on whether the backups survive the loss of this server, and what they cover. */
function Status({ o }: { o: BackupOverview }) {
  const tone = !o.configured || o.failed > 0 ? 'warning' : o.lastOffsite ? 'success' : 'neutral'
  const line = !o.configured
    ? 'Backups stay on this server only'
    : o.failed > 0
      ? `${o.failed} ${o.failed === 1 ? 'copy' : 'copies'} failed this week`
      : o.lastOffsite
        ? 'Copied off this server'
        : 'Off-site copies start with the next backup'
  const detail = [
    o.configured && o.lastOffsite && `latest ${relativeTime(o.lastOffsite)}`,
    o.configured && o.waiting > 0 && `${o.waiting} waiting`,
  ].filter(Boolean)
  const covered = [
    [o.databases, 'database', 'databases'],
    [o.volumes, 'volume', 'volumes'],
    [o.buckets, 'bucket', 'buckets'],
  ]
    .filter(([n]) => (n as number) > 0)
    .map(([n, one, many]) => `${n} ${n === 1 ? one : many}`)
  return (
    <div>
      <p className="flex items-center gap-2.5 text-title font-semibold tracking-[-0.01em]">
        <span
          aria-hidden
          className={cn(
            'size-2.5 shrink-0 rounded-full',
            tone === 'success' ? 'bg-success' : tone === 'warning' ? 'bg-warning' : 'bg-fg-subtle',
          )}
        />
        {line}
        {detail.length > 0 && <span className="text-lead font-normal text-fg-muted">· {detail.join(' · ')}</span>}
      </p>
      <p className="mt-1.5 pl-5 text-body text-fg-muted">
        {!o.configured ? 'If this server is lost, its backups go with it. ' : ''}
        {covered.length > 0 ? `Covers ${covered.join(', ')}.` : 'Nothing to back up yet.'}
      </p>
    </div>
  )
}

/** Servera's own database: backed up every day, the last 14 kept; "Back Up Now" for before a change. */
function ServeraDatabase() {
  const list = useQuery({ queryKey: keys.controlPlaneBackups, queryFn: api.controlPlaneBackups })
  const qc = useQueryClient()
  const [done, flashDone] = useFlash()
  const [all, setAll] = useState(false)
  const [fresh, markFresh] = useFresh(2400)
  const create = useMutation({
    mutationFn: api.createControlPlaneBackup,
    onSuccess: (b) => {
      if (b.error) toast.error(b.error)
      else {
        flashDone()
        markFresh(b.location)
      }
      void qc.invalidateQueries({ queryKey: keys.controlPlaneBackups })
    },
  })
  const rows = list.data ? (all ? list.data : list.data.slice(0, 5)) : []

  return (
    <Section
      title="Servera’s database"
      info={
        <>
          Projects, settings and encrypted variables, backed up every day; the last 14 are kept. Restoring them on a new server
          also needs <span className="font-mono">SERVERA_SECRET_KEY</span>, which the recovery kit tells you where to find.
        </>
      }
      action={
        <DoneButton size="sm" loading={create.isPending} done={done} doneLabel="Backed Up" onClick={() => create.mutate()}>
          Back Up Now
        </DoneButton>
      }
    >
      {list.isPending ? (
        <SkeletonRows rows={2} />
      ) : list.isError ? (
        <ErrorState message={errorMessage(list.error)} onRetry={() => void list.refetch()} />
      ) : list.data.length === 0 ? (
        <p className="text-body text-fg-muted">The first backup runs within a day.</p>
      ) : (
        <ul className={listClass}>
          {rows.map((b) => (
            <li
              key={b.location}
              className={cn('flex items-center gap-3 px-3 py-3 text-body transition-colors hover:bg-surface-2/60', fresh === b.location && 'animate-row-fresh')}
            >
              <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)} className="w-28 shrink-0">
                {relativeTime(b.createdAt)}
              </time>
              <span className="min-w-0 flex-1 truncate text-caption text-danger" title={b.error}>
                {b.error}
              </span>
              <span className="text-caption text-fg-muted tabular-nums">{bytes(b.sizeBytes)}</span>
              <Offsite backup={b} />
            </li>
          ))}
          {list.data.length > 5 && (
            <li>
              <button type="button" onClick={() => setAll((a) => !a)} className="px-3 py-2 text-caption font-medium text-fg-muted hover:text-fg">
                {all ? 'Show fewer' : `Show all ${list.data.length}`}
              </button>
            </li>
          )}
        </ul>
      )}
    </Section>
  )
}

function Offsite({ backup: b }: { backup: ControlPlaneBackup }) {
  const [label, icon, tone] =
    b.offsite === 'uploaded'
      ? ['Copied off-site', <Cloud key="c" className="size-3.5" />, 'text-success']
      : b.offsite === 'failed'
        ? [b.error || 'The off-site copy failed', <Cloud key="c" className="size-3.5" />, 'text-danger']
        : ['On this server only', <CloudOff key="c" className="size-3.5" />, 'text-fg-subtle']
  return (
    <Tooltip content={label}>
      <span tabIndex={0} aria-label={label} className={cn('inline-flex w-5 justify-center', tone)}>
        {icon}
      </span>
    </Tooltip>
  )
}
