import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Eye, EyeOff, History, Trash2 } from 'lucide-react'
import { BackUpIcon } from '@/components/ui/acts'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Page } from '@/components/Page'
import { Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { CodeBlock, CodeTabs } from '@/components/ui/CopyField'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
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
import { backupWords, wouldLose } from './bucketBackup'
import type { ServiceContext } from './ServicePage'
import { notCreated, useBucket } from './useBucket'

/** What a bucket shows first: how much is in it, how to reach it, and its backup. */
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
        {!failure && !b?.gone && <Facts ctx={ctx} b={b} />}
        {!failure && !b?.gone && <BackupRow ctx={ctx} b={b} />}
      </Groups>
    </Page>
  )
}

// ---- how it is --------------------------------------------------------------------------------

function Head({ ctx, b }: { ctx: ServiceContext; b?: BucketInfo }) {
  const [connecting, setConnecting] = useState(false)
  if (!b) {
    return (
      <State tone="neutral">
        <Skeleton className="h-6 w-28 animate-appear" />
      </State>
    )
  }
  if (b.gone) return <Lost ctx={ctx} b={b} />
  const word = serviceWords[b.objects === undefined ? 'unknown' : 'online']
  // With nothing in it, this is the first thing to do; unless what was in it should come back.
  const first = b.objects === 0 && !b.backup?.mirroredObjects
  return (
    <>
      <State
        tone={word.tone}
        aside={b.objects === undefined ? 'The storage does not answer' : b.objects > 0 && pluralize(b.objects, 'object')}
        action={
          b.secretAccessKey && (
            <Button variant={first ? 'primary' : 'secondary'} onClick={() => setConnecting(true)}>
              Connect
            </Button>
          )
        }
      >
        {b.objects === undefined ? word.label : <span title={`Created ${absoluteTime(b.createdAt)}`}>{b.objects > 0 ? bytes(b.sizeBytes) : 'Empty'}</span>}
      </State>
      <DialogRoot open={connecting} onOpenChange={setConnecting}>
        <DialogContent size="lg" title={`Connect to ${ctx.node.service.name}`}>
          <Lines service={ctx.node.service.name} b={b} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function State({ tone, busy, children, aside, action }: { tone: Tone; busy?: boolean; children: ReactNode; aside?: ReactNode; action?: ReactNode }) {
  return (
    <header className="flex min-h-9 flex-wrap items-center gap-x-4 gap-y-4">
      <div className="flex min-w-0 flex-1 items-center gap-3.5">
        <span aria-hidden className={cn('size-3 shrink-0 rounded-full', toneBg[tone], busy && 'animate-pulse-dot')} />
        <h1 className="min-w-0 text-heading leading-tight font-semibold tracking-[-0.025em]">
          {children}
          {aside && <span className="ml-3 text-lead font-normal tracking-normal text-fg-muted tabular-nums">{aside}</span>}
        </h1>
      </div>
      {action}
    </header>
  )
}

/** Not in this environment yet: it is there a moment after it is asked for. */
function Missing({ ctx }: { ctx: ServiceContext }) {
  const create = useDeploy(ctx.projectId, ctx.environment.id)
  const allowed = useCanDeploy(ctx.projectId)
  const busy = create.isPending || create.isSuccess || !!ctx.node.state?.doing
  if (busy) {
    return (
      <State tone="warning" busy>
        Creating
      </State>
    )
  }
  return (
    <State
      tone="neutral"
      action={
        allowed && (
          <Button variant="primary" onClick={() => create.mutate(ctx.node.service.id)}>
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
  const create = useDeploy(ctx.projectId, ctx.environment.id)
  const allowed = useCanDeploy(ctx.projectId)
  const admin = useIsProjectAdmin(ctx.projectId)
  const { mirroredAt, mirroredObjects = 0 } = b.backup ?? {}
  const kept = mirroredObjects > 0
  return (
    <>
      <State tone={serviceWords.down.tone}>{serviceWords.down.label}</State>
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
              <Button variant="primary" className="mt-4" loading={create.isPending || create.isSuccess} onClick={() => create.mutate(ctx.node.service.id)}>
                Create Again
              </Button>
            )}
      </section>
    </>
  )
}

// ---- how to reach it --------------------------------------------------------------------------

/** What any S3 client asks for. The keys are for those who may deploy here. */
function Facts({ ctx, b }: { ctx: ServiceContext; b?: BucketInfo }) {
  const allowed = useCanDeploy(ctx.projectId)
  const [shown, setShown] = useState(false)
  const secret = b?.secretAccessKey
  return (
    <Group>
      <Fact name="Endpoint" text={b?.endpoint} className="w-56" />
      <Fact name="Bucket" text={b?.bucket} className="w-36" />
      <Fact name="Region" text={b?.region} className="w-14" />
      {(b ? b.accessKeyId : allowed) && <Fact name="Access key ID" text={b?.accessKeyId} className="w-48" />}
      {(b ? secret : allowed) && (
        <Fact name="Secret access key" text={secret} shown={shown ? secret : HIDDEN} className="w-16">
          <IconButton size="sm" label={shown ? 'Hide' : 'Show'} aria-pressed={shown} onClick={() => setShown(!shown)}>
            {shown ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
          </IconButton>
        </Fact>
      )}
    </Group>
  )
}

const HIDDEN = '••••••••'

/** One of them, with its copy; a long one stands under its name on a phone. `className` is its width while it is on its way. */
function Fact({ name, text, shown = text, className, children }: { name: string; text?: string; shown?: string; className: string; children?: ReactNode }) {
  // The width of a phone's pane, less its edges and the copy, in letters of the two.
  const long = name.length * 7.5 + (shown?.length ?? 0) * 7.8 > 274
  return (
    <Row
      title={name}
      className={cn('py-1.5!', long && 'max-sm:gap-y-0.5! max-sm:pt-3! max-sm:[&>span:last-child]:w-full')}
    >
      {text ? (
        <span className="flex w-full min-w-0 items-center justify-between gap-1 text-fg-muted sm:max-w-md">
          <span className="min-w-0 font-mono text-caption text-balance break-all sm:text-right">{shown}</span>
          <span className="-mr-2 flex shrink-0">
            {children}
            <CopyButton value={text} label={`Copy ${name}`} />
          </span>
        </span>
      ) : (
        <Skeleton className={cn('h-3 animate-appear', className)} />
      )}
    </Row>
  )
}

/** The same as lines to paste: into the variables of a service here, or into a file anywhere else. */
function Lines({ service, b }: { service: string; b: BucketInfo }) {
  const [way, setWay] = useState<'variables' | 'file'>('variables')
  const values: Array<[name: string, value: string, shown?: string]> =
    way === 'variables'
      ? ['ENDPOINT', 'REGION', 'BUCKET', 'ACCESS_KEY_ID', 'SECRET_ACCESS_KEY'].map((v) => [v, `\${{${service}.${v}}}`])
      : [
          ['ENDPOINT', b.endpoint],
          ['REGION', b.region],
          ['BUCKET', b.bucket],
          ['ACCESS_KEY_ID', b.accessKeyId ?? ''],
          ['SECRET_ACCESS_KEY', b.secretAccessKey ?? '', HIDDEN],
        ]
  const lines = (say: (v: (typeof values)[number]) => string) => [...values.map((v) => `S3_${v[0]}=${say(v)}`), 'S3_FORCE_PATH_STYLE=true'].join('\n')
  return (
    <CodeBlock
      title={way === 'variables' ? 'variables' : 'file'}
      tabs={
        <CodeTabs
          tabs={[
            ['variables', 'Service Variables'],
            ['file', '.env File'],
          ]}
          value={way}
          onChange={setWay}
        />
      }
      code={lines(([, value, shown]) => shown ?? value)}
      copyValue={lines(([, value]) => value)}
    />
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
