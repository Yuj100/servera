import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type ReactElement, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Group, Row } from '@/components/Pane'
import { Unread } from '@/components/Unread'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Done } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { absoluteDate, relativeTime } from '@/lib/format'
import { useFlash, useFresh } from '@/lib/motion'
import { keys, useBackupTarget } from '@/lib/queries'
import type { BackupTarget, ControlPlaneBackup } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { reasonOf } from '../../backups/reasons'
import { moment } from '../../backups/words'
import { coverage, summary } from './coverage'
import { CoverageDialog } from './CoverageDialog'
import { DestinationDialog } from './Destination'
import { copiesNote } from './copies'
import { ownState } from './own'
import { OwnBackupsDialog } from './OwnBackupsDialog'
import { describeTarget } from './providers'
import { RecoveryKitDialog } from './RecoveryKit'

type What = 'copies' | 'remove' | 'kit' | 'coverage' | 'own'

interface Line {
  id: What
  tone?: 'danger' | 'warning'
  row: ReactElement
}

/**
 * Settings → Backups, for the installation's administrators: where copies go, the key that opens them,
 * what is backed up of everything there is, and Servera's own backup. What is wrong comes first; every
 * row opens what there is to say or do about it.
 */
export function BackupsPane() {
  const overview = useQuery({ queryKey: keys.backupOverview, queryFn: api.backupOverview, refetchInterval: (q) => (q.state.data?.ownBackupSince ? 1500 : q.state.data && copiesNote(q.state.data).note ? 5000 : false) })
  const target = useBackupTarget()
  const cover = useQuery({ queryKey: keys.backupCoverage, queryFn: api.backupCoverage })
  // The newest one follows to a new storage within a minute.
  const own = useQuery({ queryKey: keys.controlPlaneBackups, queryFn: api.controlPlaneBackups, refetchInterval: (q) => (target.data?.target && ownState(q.state.data ?? []).good?.offsite !== 'uploaded' ? 5000 : false) })
  const making = useOwnBackup(overview.data?.ownBackupSince)
  const [dialog, setDialog] = useState<{ open: boolean; what: What; n: number }>({ open: false, what: 'copies', n: 0 })
  const [works, flashWorks] = useFlash(2400)
  const qc = useQueryClient()

  const noOverview = useFailure(overview)
  const noTarget = useFailure(target)
  const failure = noOverview ?? noTarget
  const noCover = useFailure(cover)
  const noOwn = useFailure(own)
  if (failure) {
    return <PageError title="Backups could not be read" error={failure} onRetry={() => void Promise.all([overview.refetch(), target.refetch()])} />
  }
  if (!overview.data || !target.data || (cover.isPending && !noCover) || (own.isPending && !noOwn)) return <SkeletonRows rows={4} />

  const o = overview.data
  const t = target.data.target ?? null
  const place = t && describeTarget(t).name
  const rows = coverage(cover.data ?? [], !!t)
  const all = summary(rows)
  const mine = ownState(own.data ?? [])
  const show = (what: What) => setDialog((d) => ({ open: true, what, n: d.n + 1 }))
  const props = (what: What) => ({ open: dialog.open && dialog.what === what, onOpenChange: (open: boolean) => setDialog((d) => ({ ...d, open })) })

  const copies = t && copiesNote(o)
  const lines: Line[] = [
    t
      ? {
          id: 'copies',
          tone: copies?.tone,
          row: (
            <Row
              title="Copies elsewhere"
              note={copies?.note}
              tone={copies?.tone}
              value={
                <Value>
                  {works ? (
                    <Done>Connected</Done>
                  ) : (
                    <>
                      <span className="min-w-0 truncate">{place}</span>
                      {o.lastOffsite && <span className="shrink-0 max-sm:hidden">, {relativeTime(o.lastOffsite)}</span>}
                    </>
                  )}
                </Value>
              }
              onPress={() => show('copies')}
            />
          ),
        }
      : {
          id: 'copies',
          tone: 'warning',
          row: (
            <Row title="Copies elsewhere" note="Losing a server would lose its backups too" tone="warning">
              <Button size="sm" variant="primary" onClick={() => show('copies')}>
                Set Up…
              </Button>
            </Row>
          ),
        },
    t && !o.kitSavedAt
      ? {
          id: 'kit',
          tone: 'warning',
          row: (
            <Row title="Recovery kit" note="Not saved yet" tone="warning">
              <Button size="sm" variant="primary" onClick={() => show('kit')}>
                Save…
              </Button>
            </Row>
          ),
        }
      : { id: 'kit', row: <Row title="Recovery kit" value={o.kitSavedAt ? `Saved ${absoluteDate(o.kitSavedAt)}` : 'Not saved'} onPress={() => show('kit')} /> },
    noCover
      ? { id: 'coverage', tone: 'danger', row: <Unread title="Databases and volumes" error={noCover} onRetry={cover.refetch} /> }
      : {
          id: 'coverage',
          tone: all.tone,
          row: (
            <Row
              title={all.title}
              note={all.note}
              tone={all.tone}
              value={
                <>
                  {all.value}
                  {/^(All|Both|\d)/.test(all.value) && <span className="max-sm:hidden"> backed up</span>}
                </>
              }
              onPress={rows.length > 0 ? () => show('coverage') : undefined}
            />
          ),
        },
    noOwn
      ? { id: 'own', tone: 'danger', row: <Unread title="Servera’s own backup" error={noOwn} onRetry={own.refetch} /> }
      : {
          id: 'own',
          tone: mine.note ? 'danger' : undefined,
          row: (
            <Row
              title="Servera’s own backup"
              note={mine.note}
              tone="danger"
              value={making.since ? <span className="text-warning">Backing up…</span> : mine.good ? moment(mine.good.createdAt) : 'None yet'}
              onPress={() => show('own')}
            />
          ),
        },
  ]
  const wrong = (l: Line) => l.tone === 'danger'

  return (
    <>
      <Group>
        {[...lines.filter(wrong), ...lines.filter((l) => !wrong(l))].map(({ id, row }) => (
          <div key={id}>{row}</div>
        ))}
      </Group>
      <DestinationDialog
        key={`copies ${dialog.what === 'copies' ? dialog.n : ''}`}
        {...props('copies')}
        current={t}
        trouble={copies?.tone && o.failedReason}
        onSaved={() => {
          flashWorks()
          for (const k of [keys.backupTarget, keys.backupOverview, keys.backupCoverage, keys.controlPlaneBackups]) void qc.invalidateQueries({ queryKey: k })
        }}
        onRemove={() => show('remove')}
      />
      {t && <RemoveDialog {...props('remove')} target={t} />}
      <RecoveryKitDialog key={`kit ${dialog.what === 'kit' ? dialog.n : ''}`} {...props('kit')} savedAt={o.kitSavedAt} target={t} />
      <CoverageDialog key={`coverage ${dialog.what === 'coverage' ? dialog.n : ''}`} {...props('coverage')} title={titleOf(all.title)} rows={rows} />
      <OwnBackupsDialog {...props('own')} list={own.data ?? []} elsewhere={!!t} making={making.since} fresh={making.fresh} onBackUp={making.start} />
    </>
  )
}

/** "Databases, volumes and buckets", as a dialog's title. */
const titleOf = (words: string) => words.replace(/\b(volumes|buckets)\b/g, (w) => w.charAt(0).toUpperCase() + w.slice(1))

/** A value as long as a storage's name: it gives way before the title does. */
const Value = ({ children }: { children: ReactNode }) => <span className="flex max-w-[46vw] sm:max-w-96">{children}</span>

/**
 * One more backup of Servera's own database, watched from the row and from its dialog alike. The server
 * makes it to its end whether or not anybody watches, and says since when.
 */
function useOwnBackup(running: string | undefined) {
  const qc = useQueryClient()
  const [fresh, markFresh] = useFresh(2400)
  const create = useMutation({
    mutationFn: api.createControlPlaneBackup,
    meta: { silent: true },
    onError: (err) => toast.error('Servera was not backed up', { description: reasonOf(errorMessage(err)) }),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.backupOverview }),
  })
  const now = running ? Date.parse(running) : create.isPending ? create.submittedAt : null
  // It is said to run until the list has it.
  const [since, setSince] = useState(now)
  if (now !== null && now !== since) setSince(now)
  useEffect(() => {
    if (now !== null || since === null) return
    const last = qc.getQueryData<ControlPlaneBackup[]>(keys.controlPlaneBackups)?.[0]?.location
    void qc
      .fetchQuery({ queryKey: keys.controlPlaneBackups, queryFn: api.controlPlaneBackups, staleTime: 0 })
      .then(([made]) => made && made.location !== last && markFresh(made.location))
      .catch(() => {}) // the list says so
      .finally(() => setSince(null))
  }, [now, since, qc, markFresh])
  return { since, fresh, start: () => create.mutate() }
}

function RemoveDialog({ open, onOpenChange, target }: { open: boolean; onOpenChange: (open: boolean) => void; target: BackupTarget }) {
  const qc = useQueryClient()
  const { name } = describeTarget(target)
  const remove = useMutation({
    mutationFn: api.deleteBackupTarget,
    onSuccess: () => {
      onOpenChange(false)
      for (const k of [keys.backupTarget, keys.backupOverview]) void qc.invalidateQueries({ queryKey: k })
    },
  })
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Remove ${name}?`}
      description="New backups then stay on your own servers. The copies that are there already are not deleted."
      confirmLabel="Remove"
      danger
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
    />
  )
}
