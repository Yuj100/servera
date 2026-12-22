import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { InfoTip } from '@/components/ui/InfoTip'
import { Skeleton } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { absoluteTime, bytes, relativeTime } from '@/lib/format'
import { keys, useDatabaseAction, usePutConfig } from '@/lib/queries'
import type { Backup, BackupConfig, RecoveryInfo } from '@/lib/types'
import { normalize } from './normalize'
import { PointInTimePicker } from './PointInTimePicker'
import type { ServicePanelContext } from './ServicePanel'

/** How far back point-in-time recovery can reach (ADR 0047). */
const WINDOWS = [1, 3, 7, 14, 30]

/**
 * Restore to a point in time: the latest restore point (a Postgres base backup, a MySQL or MariaDB
 * dump with its log position) before the chosen second, with the WAL or binary log replayed up to
 * it, into a NEW service. The database itself is never touched.
 */
export function PitrCard({
  ctx,
  recovery,
  recoveryError,
  latestBase,
  takingRestorePoint,
  onTakeRestorePoint,
}: {
  ctx: ServicePanelContext
  recovery: RecoveryInfo | undefined
  recoveryError: unknown
  /** Postgres: the newest base backup, the restore point recovery starts from. */
  latestBase?: Backup
  takingRestorePoint?: boolean
  onTakeRestorePoint?: () => void
}) {
  const { service } = ctx.node
  const envId = ctx.environment.id
  const mysql = service.database?.engine === 'mysql'
  const [targetDate, setTargetDate] = useState<Date | null>(null)
  const [confirm, setConfirm] = useState(false)
  // "Now" as of the last interaction with the picker (render must stay pure).
  const [now, setNow] = useState(() => Date.now())
  const qc = useQueryClient()

  const restore = useMutation({
    mutationFn: (iso: string) => api.pointInTimeRestore(service.id, envId, iso),
    onSuccess: async (svc) => {
      setConfirm(false)
      toast.success(`${svc.name} created`, { description: `${service.name} was not changed.` })
      await qc.refetchQueries({ queryKey: keys.canvas(ctx.projectId, envId) })
      ctx.selectService(svc.id)
    },
    onError: () => setConfirm(false),
  })

  if (recoveryError) return <ErrorState message={errorMessage(recoveryError)} />
  if (!recovery) return <Skeleton className="h-24 w-full rounded-lg" />

  const earliest = recovery.earliest ? new Date(recovery.earliest) : null
  const off = !mysql && recovery.pitrSetting === false

  // What the line under the title says, and the action beside it.
  let summary: ReactNode
  let action: ReactNode = null
  if (off) {
    summary = recovery.archiving ? 'Turns off with the next deploy' : 'Off · daily backups only'
    action = <TurnOnPitr ctx={ctx} />
  } else if (mysql && !recovery.pitr) {
    summary = <MySQLLogState ctx={ctx} recovery={recovery} />
  } else if (!recovery.pitr) {
    summary = (
      <span className="inline-flex items-center gap-1.5">
        Not available for this database
        <InfoTip>
          It was created before WAL archiving existed. Create a new PostgreSQL service and import the data into it
          (Import data from URL, below) to have it.
        </InfoTip>
      </span>
    )
  } else if (!earliest) {
    summary = 'Starts with the first restore point'
    if (!mysql && onTakeRestorePoint) {
      action = (
        <Button size="sm" loading={takingRestorePoint} onClick={onTakeRestorePoint}>
          Take One Now
        </Button>
      )
    }
  } else {
    summary = (
      <>
        Any second from <span title={absoluteTime(recovery.earliest)}>{absoluteTime(recovery.earliest)}</span> to now
      </>
    )
  }
  if (!mysql && recovery.pitr && !off) action = action ?? <TurnOffPitr ctx={ctx} recovery={recovery} />
  const restorable = recovery.pitr && !off && !!earliest

  return (
    <section className="flex flex-col gap-3" aria-labelledby="pitr-title">
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <h3 id="pitr-title" className="flex items-center gap-1.5 text-lead font-semibold tracking-tight">
            Restore to a point in time
            <InfoTip>
              The data as it was at the second you choose, in a new database next to this one. {service.name} keeps
              running unchanged.
            </InfoTip>
          </h3>
          <p className="mt-0.5 text-body text-fg-muted">{summary}</p>
        </div>
        {action}
      </div>

      {restorable && (
        <form
          className="flex items-start gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (targetDate) setConfirm(true)
          }}
        >
          <div className="flex-1">
            <PointInTimePicker
              value={targetDate}
              onChange={setTargetDate}
              min={earliest!}
              max={new Date(now)}
              onOpen={() => setNow(Date.now())}
              disabled={restore.isPending}
            />
          </div>
          <Button type="submit" variant="primary" disabled={!targetDate} loading={restore.isPending}>
            Restore to New Database
          </Button>
        </form>
      )}
      {restore.isPending && (
        <p className="text-xs text-fg-muted" role="status">
          Restoring… this can take a few minutes; keep this panel open.
        </p>
      )}

      {recovery.pitr && !off && (mysql ? <MySQLFacts recovery={recovery} /> : <PgFacts ctx={ctx} recovery={recovery} latestBase={latestBase} />)}

      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => !restore.isPending && setConfirm(o)}
        title="Restore to a new database?"
        description={targetDate ? `A new database with ${service.name}'s data as of ${absoluteTime(targetDate.toISOString())}.` : undefined}
        confirmLabel="Restore"
        loading={restore.isPending}
        onConfirm={() => targetDate && restore.mutate(targetDate.toISOString())}
      />
    </section>
  )
}

/** One quiet line of facts: the window, the archive's size, the restore points, off-site shipping. */
function PgFacts({ ctx, recovery, latestBase }: { ctx: ServicePanelContext; recovery: RecoveryInfo; latestBase?: Backup }) {
  const { save, pending } = useSavePitr(ctx)
  const days = recovery.pitrDays ?? 7
  const size = recovery.walShipping?.archiveBytes
  const wal = recovery.walShipping
  return (
    <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-fg-muted">
      <label htmlFor="pitr-days" className="sr-only">
        Recovery window
      </label>
      <select
        id="pitr-days"
        className="select-chevron -ml-1.5 h-7 cursor-pointer appearance-none rounded-xs bg-transparent bg-no-repeat pr-4 sm:pr-7 pl-1.5 text-xs text-fg hover:bg-surface-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-soft)] disabled:opacity-60"
        value={String(days)}
        disabled={pending}
        onChange={(e) => save({ pitrDays: Number(e.target.value) === 7 ? undefined : Number(e.target.value) })}
      >
        {WINDOWS.map((d) => (
          <option key={d} value={d}>
            {d === 1 ? 'Last day' : `Last ${d} days`}
          </option>
        ))}
      </select>
      {size != null && <Fact>{bytes(size)} archived</Fact>}
      {latestBase?.status === 'failed' ? (
        <Fact>
          <Tooltip content={latestBase.statusDetail || 'The restore point failed'}>
            <span tabIndex={0} className="text-danger">
              Last restore point failed
            </span>
          </Tooltip>
        </Fact>
      ) : (
        latestBase && <Fact>Restore point {relativeTime(latestBase.createdAt)}</Fact>
      )}
      {recovery.offsite &&
        (wal?.lastError ? (
          <Fact>
            <Tooltip content={wal.lastError}>
              <span tabIndex={0} className="text-danger">
                Off-site shipping failing
              </span>
            </Tooltip>
          </Fact>
        ) : (
          wal?.lastShippedAt && <Fact>Shipped off-site {relativeTime(wal.lastShippedAt)}</Fact>
        ))}
      {recovery.archiving === false && <Fact>Turns on with the next deploy</Fact>}
    </div>
  )
}

function MySQLFacts({ recovery }: { recovery: RecoveryInfo }) {
  return (
    <div className="flex flex-wrap items-center gap-x-1.5 text-xs text-fg-muted">
      <span>{recovery.binlog?.shippedAt ? `Binary log copied ${relativeTime(recovery.binlog.shippedAt)}` : 'Binary log not copied yet'}</span>
      {recovery.offsite && <Fact>also off-site</Fact>}
      {recovery.binlog?.error && (
        <Fact>
          <Tooltip content={recovery.binlog.error}>
            <span tabIndex={0} className="text-danger">
              Copying failing
            </span>
          </Tooltip>
        </Fact>
      )}
    </div>
  )
}

function Fact({ children }: { children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden className="text-fg-subtle">
        ·
      </span>
      {children}
    </span>
  )
}

/** MySQL and MariaDB before recovery is ready: the binary log's state, and turning it on for MariaDB. */
function MySQLLogState({ ctx, recovery }: { ctx: ServicePanelContext; recovery: RecoveryInfo }) {
  const { service } = ctx.node
  const staged = service.template === 'mariadb' && /--log-bin/.test(ctx.node.config.deploy.startCommand ?? '')
  const enable = useDatabaseAction(service.id, ctx.environment.id, (r) => {
    ctx.markPending()
    toast.info(r.message)
  })
  if (service.template === 'mariadb' && !recovery.binlog?.enabled) {
    if (staged) return <>Turns on with the next deploy</>
    return (
      <span className="inline-flex items-center gap-2">
        Needs the binary log, which restarts the database
        <Button size="sm" variant="primary" loading={enable.isPending} onClick={() => enable.mutate({ action: 'enable-binlog' })}>
          Turn On
        </Button>
      </span>
    )
  }
  if (recovery.binlog?.error) return <span className="text-danger">The binary log could not be copied: {recovery.binlog.error}</span>
  return <>Starts with the first copy of the binary log</>
}

/** Saves a Postgres database's point-in-time recovery settings (ADR 0047). */
function useSavePitr(ctx: ServicePanelContext) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  const qc = useQueryClient()
  const put = usePutConfig(ctx.projectId, service.id, envId)
  const save = (backup: Partial<BackupConfig>, after?: () => void) =>
    put.mutate(normalize({ ...config, backup: { ...config.backup, ...backup } }), {
      // On and off restart the database with its next deploy; the window applies within minutes.
      onSuccess: () => {
        if ('pitr' in backup) ctx.markPending()
        void qc.invalidateQueries({ queryKey: keys.recovery(service.id, envId) })
        after?.()
      },
    })
  return { save, pending: put.isPending }
}

function TurnOffPitr({ ctx, recovery }: { ctx: ServicePanelContext; recovery: RecoveryInfo }) {
  const { save, pending } = useSavePitr(ctx)
  const [open, setOpen] = useState(false)
  const size = recovery.walShipping?.archiveBytes
  return (
    <>
      <Button size="sm" variant="ghost" onClick={() => setOpen(true)}>
        Turn Off
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(o) => !pending && setOpen(o)}
        title="Turn off point-in-time recovery?"
        description={`${ctx.node.service.name} restarts with its next deploy and its archive${size ? ` (${bytes(size)})` : ''} is deleted. Daily backups go on.`}
        confirmLabel="Turn Off"
        danger
        loading={pending}
        onConfirm={() => save({ pitr: false }, () => setOpen(false))}
      />
    </>
  )
}

function TurnOnPitr({ ctx }: { ctx: ServicePanelContext }) {
  const { save, pending } = useSavePitr(ctx)
  return (
    <Tooltip content="Restarts the database with its next deploy">
      <Button size="sm" variant="primary" loading={pending} onClick={() => save({ pitr: undefined })}>
        Turn On
      </Button>
    </Tooltip>
  )
}
