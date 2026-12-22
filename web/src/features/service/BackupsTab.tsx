import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Archive, Cloud, CloudAlert, CloudOff, CloudUpload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Page } from '@/components/Page'
import { StatusDot } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { InfoTip } from '@/components/ui/InfoTip'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { describeSchedule, lossIfServerLost } from '@/lib/backupSchedule'
import { absoluteTime, bytes, relativeTime } from '@/lib/format'
import { finishedBackup, keys, useBackups, useCreateBackup, useRecovery, useRestoreBackup, type BackupWatch } from '@/lib/queries'
import { engineInfo } from '@/lib/serviceKind'
import { backupStatusInfo } from '@/lib/status'
import type { Backup } from '@/lib/types'
import { DrillsCard } from './DrillsCard'
import { PitrCard } from './PitrCard'
import type { ServiceContext } from './ServicePage'

// What Import data from URL shows per database: the source URL's shape and the variable that holds it
// on Railway.
interface ImportSource {
  placeholder: string
  railwayVariable?: string
}
const IMPORT_SOURCES: Record<string, ImportSource | undefined> = {
  postgres: { placeholder: 'postgresql://user:password@host:port/db', railwayVariable: 'DATABASE_PUBLIC_URL' },
  mysql: { placeholder: 'mysql://root:password@host:port', railwayVariable: 'MYSQL_PUBLIC_URL' },
  mariadb: { placeholder: 'mysql://root:password@host:port' },
  mongo: { placeholder: 'mongodb://user:password@host:port', railwayVariable: 'MONGO_PUBLIC_URL' },
  valkey: { placeholder: 'redis://default:password@host:port', railwayVariable: 'REDIS_PUBLIC_URL' },
  redis: { placeholder: 'redis://default:password@host:port', railwayVariable: 'REDIS_PUBLIC_URL' },
}

export function BackupsTab(props: { ctx: ServiceContext }) {
  return (
    <Page>
      <Backups {...props} />
    </Page>
  )
}

function Backups({ ctx }: { ctx: ServiceContext }) {
  const { service, config } = ctx.node
  const envId = ctx.environment.id
  // When a backup was requested; polling continues until it shows up as finished.
  const [requested, setRequested] = useState<BackupWatch | null>(null)
  const backups = useBackups(service.id, envId, requested)
  const done = finishedBackup(backups.data, requested)
  const recovery = useRecovery(service.id, envId)
  const qc = useQueryClient()
  const [restoreTarget, setRestoreTarget] = useState<Backup | null>(null)
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.backups(service.id, envId) })
  const announced = useRef(new Set<string>())

  useEffect(() => {
    if (!done || announced.current.has(done.id)) return
    announced.current.add(done.id)
    const what = done.kind === 'base' ? 'Restore point' : 'Backup'
    if (done.status === 'succeeded') toast.success(`${what} completed`)
    else toast.error(`${what} failed: ${done.statusDetail || 'unknown error'}`)
    void qc.invalidateQueries({ queryKey: keys.recovery(service.id, envId) })
  }, [done, qc, service.id, envId])

  const create = useCreateBackup(service.id, envId)
  const take = (kind: 'logical' | 'base') =>
    create.mutate(kind, {
      onSuccess: () => {
        setRequested({ since: Date.now(), kind })
        toast.message(kind === 'base' ? 'Taking a restore point' : 'Backup started')
      },
    })
  const restore = useRestoreBackup(service.id, envId, () => {
    setRestoreTarget(null)
    toast.success('Backup restored')
  })
  const busy = (kind: 'logical' | 'base') =>
    (create.isPending && create.variables === kind) || (requested?.kind === kind && !done)

  // Base backups serve point-in-time recovery only (ADR 0047): they are its restore points, not
  // backups to restore here.
  const list = backups.data?.filter((b) => b.kind !== 'base') ?? []
  const latestBase = backups.data?.find((b) => b.kind === 'base')
  const offsite = recovery.data?.offsite

  return (
    <div className="flex flex-col gap-10 px-4 sm:px-7 pt-6 pb-10">
      {service.database?.pointInTimeRecovery && (
        <PitrCard
          ctx={ctx}
          recovery={recovery.data}
          recoveryError={recovery.error}
          latestBase={latestBase}
          takingRestorePoint={busy('base')}
          onTakeRestorePoint={() => take('base')}
        />
      )}

      <section className="flex flex-col gap-3" aria-labelledby="backups-title">
        <div className="flex items-center gap-3">
          <div className="min-w-0 flex-1">
            <h3 id="backups-title" className="text-lead font-semibold tracking-tight">
              Backups
            </h3>
            <p className="mt-0.5 flex items-center gap-1.5 text-body text-fg-muted">
              {config.backup.schedule
                ? `${capitalize(describeSchedule(config.backup.schedule))} · kept ${config.backup.retentionDays ?? 14} days`
                : 'No schedule'}
              {recovery.data && (
                <Tooltip
                  content={
                    <span className="block max-w-72 leading-relaxed">
                      If this server is lost, you can lose{' '}
                      {lossIfServerLost(config.backup.schedule, recovery.data.pitr, !!offsite)}
                    </span>
                  }
                >
                  <span tabIndex={0} className={`inline-flex items-center gap-1 ${offsite ? '' : 'text-warning'}`}>
                    · {offsite ? <Cloud className="size-3.5" /> : <CloudOff className="size-3.5" />}
                    {offsite ? 'Off-site' : 'This server only'}
                  </span>
                </Tooltip>
              )}
            </p>
          </div>
          <Button variant="primary" icon={<Archive className="size-3.5" />} loading={busy('logical')} onClick={() => take('logical')}>
            Back Up Now
          </Button>
        </div>

        {backups.isPending ? (
          <SkeletonRows rows={3} />
        ) : backups.isError ? (
          <ErrorState message={errorMessage(backups.error)} onRetry={() => void backups.refetch()} />
        ) : list.length === 0 ? (
          <p className="py-2 text-body text-fg-muted">No backups yet</p>
        ) : (
          <ul className="-mx-2.5">
            {list.map((b) => (
              <li key={b.id} className="flex min-h-11 items-center gap-3 rounded-control px-2.5 py-1.5 transition-colors hover:bg-surface-2">
                {/* The dot says how it went; words only when it did not simply work. */}
                <StatusDot info={backupStatusInfo(b.status)} />
                <span className="sr-only">{backupStatusInfo(b.status).label}</span>
                <div className="min-w-0 flex-1">
                  <p className="text-body">
                    <time dateTime={b.createdAt} title={absoluteTime(b.createdAt)}>
                      {relativeTime(b.createdAt)}
                    </time>
                    <span className="text-fg-subtle">
                      {b.status === 'running' || b.status === 'pending' ? ' · Backing up…' : b.sizeBytes > 0 ? ` · ${bytes(b.sizeBytes)}` : ''}
                      {b.trigger !== 'schedule' && ` · ${triggerWords[b.trigger] ?? b.trigger}`}
                    </span>
                  </p>
                  {b.status === 'failed' && (
                    <p className="truncate text-xs text-danger" title={b.statusDetail}>
                      {b.statusDetail || 'Failed'}
                    </p>
                  )}
                </div>
                <OffsiteIcon backup={b} />
                {b.status === 'succeeded' && (
                  <Button size="sm" variant="ghost" onClick={() => setRestoreTarget(b)}>
                    Restore
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <DrillsCard ctx={ctx} intervalDays={config.backup.drillIntervalDays} />

      {service.database?.importFromUrl && <ImportDataSection ctx={ctx} onDone={refresh} />}

      <ConfirmDialog
        open={restoreTarget !== null}
        onOpenChange={(o) => !o && setRestoreTarget(null)}
        title="Restore this backup?"
        description={
          restoreTarget
            ? `${service.name}'s data is replaced with the backup from ${absoluteTime(restoreTarget.createdAt)}. A safety backup is taken first.`
            : undefined
        }
        confirmLabel="Restore Backup"
        loading={restore.isPending}
        onConfirm={() => restoreTarget && restore.mutate(restoreTarget)}
      />
    </div>
  )
}

const triggerWords: Record<string, string> = {
  manual: 'manual',
  'pre-restore': 'before a restore',
  'pre-delete': 'before a delete',
  'pre-import': 'before an import',
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** Where a backup's copy is: off-site, on its way there, failed to get there, or here only. */
function OffsiteIcon({ backup: b }: { backup: Backup }) {
  const [Icon, cls, tip] =
    b.offsiteStatus === 'uploaded'
      ? [Cloud, 'text-fg-subtle', `Encrypted copy off-site${b.offsiteAt ? `, ${relativeTime(b.offsiteAt)}` : ''}`]
      : b.offsiteStatus === 'pending'
        ? [CloudUpload, 'text-fg-subtle animate-shimmer', 'Uploading the encrypted copy off-site']
        : b.offsiteStatus === 'failed'
          ? [CloudAlert, 'text-danger', b.offsiteDetail || 'The off-site upload failed; it is retried.']
          : [CloudOff, 'text-fg-subtle', 'On this server only']
  return (
    <Tooltip content={tip}>
      <span tabIndex={0} aria-label={tip} className={`inline-flex ${cls}`}>
        <Icon className="size-4" />
      </span>
    </Tooltip>
  )
}

function ImportDataSection({ ctx, onDone }: { ctx: ServiceContext; onDone: () => void }) {
  const { service } = ctx.node
  const source = IMPORT_SOURCES[service.template]
  const [url, setUrl] = useState('')
  const [confirm, setConfirm] = useState(false)
  const engine = engineInfo(service)?.label ?? service.template
  const importData = useMutation({
    mutationFn: () => api.importData(service.id, ctx.environment.id, url.trim()),
    // Its toast says that it was the import that failed.
    meta: { silent: true },
    onSuccess: () => {
      setConfirm(false)
      setUrl('')
      toast.success('Data imported')
      onDone()
    },
    onError: (err) => {
      setConfirm(false)
      toast.error(`Import failed: ${errorMessage(err)}`)
      onDone()
    },
  })

  return (
    <section className="flex flex-col gap-3" aria-labelledby="import-data-title">
      <div>
        <h3 id="import-data-title" className="flex items-center gap-1.5 text-lead font-semibold tracking-tight">
          Import data from URL
          <InfoTip>
            Copies a whole {engine} database into this one. The URL is used once and never stored.
            {source?.railwayVariable && (
              <>
                {' '}
                On Railway it is the source database’s <code className="font-mono">{source.railwayVariable}</code>.
              </>
            )}
          </InfoTip>
        </h3>
        <p className="mt-0.5 text-body text-fg-muted">Replaces this database’s data.</p>
      </div>
      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setConfirm(true)
        }}
      >
        <Field label="Connection URL" htmlFor="import-url" className="flex-1">
          <Input
            id="import-url"
            type="password"
            autoComplete="off"
            spellCheck={false}
            placeholder={source?.placeholder}
            value={url}
            disabled={importData.isPending}
            onChange={(e) => setUrl(e.target.value)}
          />
        </Field>
        <Button type="submit" disabled={!url.trim()} loading={importData.isPending}>
          Import Data
        </Button>
      </form>
      {importData.isPending && (
        <p className="text-xs text-fg-muted" role="status">
          Importing… keep this panel open.
        </p>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => !importData.isPending && setConfirm(o)}
        title="Replace this database's data?"
        description={`All current data in ${service.name} is replaced with the data from the source database. A safety backup is taken first.`}
        confirmLabel="Import and Replace"
        loading={importData.isPending}
        onConfirm={() => importData.mutate()}
      />
    </section>
  )
}
