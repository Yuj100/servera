import { useMutation, useQueryClient } from '@tanstack/react-query'
import { History, Trash2 } from 'lucide-react'
import { BackUpIcon } from '@/components/ui/acts'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Page } from '@/components/Page'
import { Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { Spinner } from '@/components/ui/Spinner'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { absoluteTime, bytes, plainError, pluralize, relativeTime } from '@/lib/format'
import { keys, useDeploy, useIsAdmin } from '@/lib/queries'
import { toneBg, type Tone } from '@/lib/status'
import type { BucketInfo } from '@/lib/types'
import { useFailure } from '@/lib/useFailure'
import { serviceWords } from '@/lib/words'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { ActionsMenu } from './ActionsMenu'
import { backupWords, wouldLose } from './bucketBackup'
import { BucketConnect } from './BucketConnect'
import { useServiceActions } from './serviceActions'
import type { ServiceContext } from './ServicePage'
import { notCreated, useBucket } from './useBucket'

/** What a bucket shows first: how much is in it, with the way to use it, and its backup. */
export function BucketOverview({ ctx }: { ctx: ServiceContext }) {
  const bucket = useBucket(ctx)
  const failure = useFailure(bucket)
  const b = bucket.data
  if (failure && !notCreated(failure)) {
    return (
      <Page>
        <PageError error={failure} onRetry={() => void bucket.refetch()} />
      </Page>
    )
  }
  return (
    <Page>
      <Groups>
        {failure ? <Missing ctx={ctx} /> : <Head ctx={ctx} b={b} />}
        {!failure && !b?.gone && <BackupRow ctx={ctx} b={b} />}
      </Groups>
    </Page>
  )
}

// ---- how it is --------------------------------------------------------------------------------

function Head({ ctx, b }: { ctx: ServiceContext; b?: BucketInfo }) {
  if (!b) {
    return (
      <State ctx={ctx} tone="neutral">
        <Skeleton className="h-6 w-28 animate-appear" />
      </State>
    )
  }
  if (b.gone) return <Lost ctx={ctx} b={b} />
  const word = serviceWords[b.objects === undefined ? 'unknown' : 'online']
  // With nothing in it, this is the first thing to do; unless what was in it should come back.
  const first = b.objects === 0 && !b.backup?.mirroredObjects
  return (
    <State
      ctx={ctx}
      tone={word.tone}
      aside={b.objects === undefined ? 'The storage does not answer' : b.objects > 0 && pluralize(b.objects, 'object')}
      action={<BucketConnect name={ctx.node.service.name} b={b} first={first} />}
    >
      {b.objects === undefined ? word.label : <span title={`Created ${absoluteTime(b.createdAt)}`}>{b.objects > 0 ? bytes(b.sizeBytes) : 'Empty'}</span>}
    </State>
  )
}

/** How it is, in large words, and at the end what there is to do with it. */
function State({ ctx, tone, busy, children, aside, action }: { ctx: ServiceContext; tone: Tone; busy?: boolean; children: ReactNode; aside?: ReactNode; action?: ReactNode }) {
  const { actions, dialogs } = useServiceActions(ctx.projectId, ctx.environment.id, ctx.node)
  return (
    <header className="flex min-h-9 flex-wrap items-center gap-x-4 gap-y-4">
      <div className="flex min-w-0 flex-1 items-center gap-3.5">
        <span aria-hidden className={cn('size-3 shrink-0 rounded-full', toneBg[tone], busy && 'animate-pulse-dot')} />
        <h1 className="min-w-0 text-heading leading-tight font-semibold tracking-[-0.025em]">
          {children}
          {aside && <span className="text-lead max-sm:mt-0.5 max-sm:block sm:ml-3 font-normal tracking-normal text-fg-muted tabular-nums">{aside}</span>}
        </h1>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {action}
        <ActionsMenu actions={actions.filter((a) => a.id !== 'delete')} />
      </div>
      {dialogs}
    </header>
  )
}

/** Makes the bucket. It is on its way until the storage has it, or until that failed. */
function useCreate({ projectId, environment, node: { service, state } }: ServiceContext) {
  const { mutate, isPending, isSuccess } = useDeploy(projectId, environment.id)
  return { run: () => mutate(service.id), busy: isPending || !!state?.doing || (isSuccess && state?.is !== 'down') }
}

/** Not in this environment yet: it is there a moment after it is asked for. */
function Missing({ ctx }: { ctx: ServiceContext }) {
  const create = useCreate(ctx)
  const allowed = useCanDeploy(ctx.projectId)
  const { state, deployment } = ctx.node
  const failed = state?.is === 'down'
  if (create.busy) {
    return (
      <State ctx={ctx} tone="warning" busy>
        Creating
      </State>
    )
  }
  return (
    <State
      ctx={ctx}
      tone={failed ? 'danger' : 'neutral'}
      aside={failed && deployment?.statusDetail}
      action={
        allowed && (
          <Button variant="primary" onClick={create.run}>
            Create Bucket
          </Button>
        )
      }
    >
      Not created
    </State>
  )
}

/** Its storage was lost, and it with it: its backup, if there is one, brings it back. */
function Lost({ ctx, b }: { ctx: ServiceContext; b: BucketInfo }) {
  const restore = useRestore(ctx)
  const create = useCreate(ctx)
  const allowed = useCanDeploy(ctx.projectId)
  const admin = useIsProjectAdmin(ctx.projectId)
  const { mirroredAt, mirroredObjects = 0 } = b.backup ?? {}
  const kept = mirroredObjects > 0
  return (
    <>
      <State ctx={ctx} tone={serviceWords.down.tone}>{serviceWords.down.label}</State>
      <section role="alert" className="pane px-5 py-5">
        <p className="text-lead leading-relaxed">
          {kept
            ? `The storage no longer has this bucket. Its backup, made ${relativeTime(mirroredAt)}, has ${pluralize(mirroredObjects, 'object')}.`
            : 'The storage no longer has this bucket, and there is no backup of it.'}
        </p>
        {kept
          ? admin && (
              <Button variant="primary" className="mt-4" loading={restore.isPending} onClick={() => restore.mutate()}>
                Restore
              </Button>
            )
          : allowed && (
              <Button variant="primary" className="mt-4" loading={create.busy} onClick={create.run}>
                Create Again
              </Button>
            )}
      </section>
    </>
  )
}

// ---- its backup -------------------------------------------------------------------------------

function useRestore(ctx: ServiceContext, onStarted?: () => void) {
  const qc = useQueryClient()
  const { id } = ctx.node.service
  const env = ctx.environment.id
  return useMutation({
    mutationFn: () => api.restoreBucket(id, env),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: keys.bucket(id, env) })
      onStarted?.()
    },
  })
}

/** Its copy in another storage: when it was made, and what can be done with it. */
function BackupRow({ ctx, b }: { ctx: ServiceContext; b?: BucketInfo }) {
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const admin = useIsProjectAdmin(ctx.projectId)
  const installation = useIsAdmin()
  const [ask, setAsk] = useState<'restore' | 'lose'>()
  const restore = useRestore(ctx, () => setAsk(undefined))
  const run = useMutation({
    mutationFn: (asIs: boolean) => api.mirrorBucket(service.id, env, asIs),
    // Said in the row.
    meta: { silent: true },
    onSettled: () => {
      setAsk(undefined)
      return qc.invalidateQueries({ queryKey: keys.bucket(service.id, env) })
    },
  })
  // A restore that ends while someone looks says so; one that failed stays in the row.
  const state = b?.backup?.restoreState
  const before = useRef(state)
  useEffect(() => {
    if (before.current === 'running' && state === 'succeeded') toast.success(b!.backup!.restoreDetail || 'Restored')
    before.current = state
  }, [state, b])

  if (!b) {
    return (
      <Group>
        <Row title="Backup">
          <Skeleton className="h-3 w-20 animate-appear" />
        </Row>
      </Group>
    )
  }
  if (!b.backup) return null
  const { offsite, mirroredAt, mirroredObjects } = b.backup
  const loses = wouldLose({ objects: b.objects, backup: b.backup })
  const words = backupWords({ objects: b.objects, backup: b.backup }, run.isPending)
  const failed = run.error && !words.busy ? errorMessage(run.error) : undefined
  const problem = words.problem ?? (failed && `Not backed up: ${plainError(failed)}`)
  const mend = words.mend ?? (problem ? 'backup' : undefined)
  const more = [
    loses ? (
      <MenuItem key="lose" danger disabled={words.busy} icon={loses === 'all' ? <Trash2 /> : <BackUpIcon />} onSelect={() => setAsk('lose')}>
        {loses === 'all' ? 'Empty Backup…' : 'Back Up as It Is…'}
      </MenuItem>
    ) : (
      mend !== 'backup' && (
        <MenuItem key="now" disabled={words.busy} icon={<BackUpIcon />} onSelect={() => run.mutate(false)}>
          Back Up Now
        </MenuItem>
      )
    ),
    mend !== 'restore' && mirroredObjects > 0 && (
      <MenuItem key="restore" disabled={words.busy} icon={<History />} onSelect={() => setAsk('restore')}>
        Restore…
      </MenuItem>
    ),
  ].filter(Boolean)
  return (
    <>
      <Group>
        <Row
          title="Backup"
          note={problem && <span title={words.answer ?? failed}>{problem}</span>}
          tone="danger"
          value={
            !problem && (
              <span className="flex items-center gap-2" title={!words.busy && mirroredAt ? `${absoluteTime(mirroredAt)}, ${pluralize(mirroredObjects, 'object')}` : undefined}>
                {words.busy && <Spinner className="size-3.5" />}
                {words.value}
              </span>
            )
          }
          to={!offsite && installation ? { to: '/settings/$pane', params: { pane: 'backups' } } : undefined}
          menu={admin && offsite && more.length > 0 && more}
          menuLabel="Backup"
        >
          {admin && mend && !words.busy && (
            <Button size="sm" onClick={() => (mend === 'restore' ? setAsk('restore') : run.mutate(false))}>
              {mend === 'restore' ? 'Restore…' : 'Try Again'}
            </Button>
          )}
        </Row>
      </Group>
      <ConfirmDialog
        open={ask === 'restore'}
        onOpenChange={(open) => !open && setAsk(undefined)}
        title={`Restore ${service.name} from Its Backup?`}
        description={`It was made ${relativeTime(mirroredAt)} and has ${pluralize(mirroredObjects, 'object')}.${b.objects === 0 ? '' : ' What has the same name in the bucket is replaced; everything else stays.'}`}
        confirmLabel="Restore"
        danger={b.objects !== 0}
        loading={restore.isPending}
        onConfirm={() => restore.mutate()}
      />
      <ConfirmDialog
        open={ask === 'lose'}
        onOpenChange={(open) => !open && setAsk(undefined)}
        title={loses === 'all' ? `Empty the Backup of ${service.name} Too?` : `Back Up ${service.name} as It Is?`}
        description={
          loses === 'all'
            ? `The bucket is empty. Its backup still has ${pluralize(mirroredObjects, 'object')}, which cannot be restored after this.`
            : 'Its restore did not finish. What is missing from the bucket leaves the backup too, and cannot be restored after this.'
        }
        confirmLabel={loses === 'all' ? 'Empty Backup' : 'Back Up'}
        danger
        loading={run.isPending}
        onConfirm={() => run.mutate(true)}
      />
    </>
  )
}
