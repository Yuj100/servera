import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { toast } from 'sonner'
import { DeleteServiceDialog } from '@/components/DeleteServiceDialog'
import { Page } from '@/components/Page'
import { ActionRow, Group, Groups, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Input, Switch } from '@/components/ui/Input'
import { Skeleton } from '@/components/ui/Skeleton'
import { Tooltip } from '@/components/ui/Tooltip'
import { api, errorMessage } from '@/lib/api'
import { pluralize } from '@/lib/format'
import { useFlash } from '@/lib/motion'
import { keys, useUpdateService } from '@/lib/queries'
import type { BucketInfo } from '@/lib/types'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import type { ServiceContext } from './ServicePage'
import { notCreated, useBucket } from './useBucket'

/** What a bucket is called, who may use it, and its end. */
export function BucketSettings({ ctx, onDeleted }: { ctx: ServiceContext; onDeleted: () => void }) {
  const { service } = ctx.node
  const admin = useIsProjectAdmin(ctx.projectId)
  const [deleting, setDeleting] = useState(false)
  return (
    <Page>
      <Groups>
        <Group>
          <NameRow ctx={ctx} />
          <BrowserRow ctx={ctx} />
          {admin && <KeysRow ctx={ctx} />}
        </Group>
        {admin && (
          <Group>
            <ActionRow danger onPress={() => setDeleting(true)}>
              Delete Bucket…
            </ActionRow>
          </Group>
        )}
      </Groups>
      <DeleteServiceDialog service={service} projectId={ctx.projectId} open={deleting} onOpenChange={setDeleting} onDeleted={onDeleted} />
    </Page>
  )
}

/** Its name, saved when the field is left. */
function NameRow({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const canEdit = useCanDeploy(ctx.projectId)
  const rename = useUpdateService(ctx.projectId)
  const id = useId()
  const [typed, setTyped] = useState<string>()
  const [saved, flash] = useFlash(1800)
  const name = (typed ?? service.name).trim()
  if (!canEdit) return <Row title="Name" value={service.name} />
  const save = () => {
    if (!name || name === service.name) return setTyped(undefined)
    rename.mutate({ id: service.id, name }, { onSuccess: () => { setTyped(undefined); flash() } })
  }
  return (
    <Row title={<label htmlFor={id}>Name</label>} className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3!">
      <span className="relative block w-full sm:w-80">
        <Input
          id={id}
          maxLength={64}
          spellCheck={false}
          autoComplete="off"
          value={typed ?? service.name}
          onChange={(e) => setTyped(e.target.value)}
          onBlur={save}
          onKeyDown={(e) => {
            if (e.key === 'Enter') save()
            if (e.key === 'Escape' && typed !== undefined) {
              e.stopPropagation()
              setTyped(undefined)
            }
          }}
        />
        {saved && (
          <span role="status" className="pointer-events-none absolute top-0 right-3.5 flex h-10 items-center">
            <DrawnCheck className="text-success" />
            <span className="sr-only">Saved</span>
          </span>
        )}
      </span>
    </Row>
  )
}

/** Whether pages in a browser may use it (CORS). A rule that someone set with an S3 client stays theirs. */
function BrowserRow({ ctx }: { ctx: ServiceContext }) {
  const { service, config } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const canEdit = useCanDeploy(ctx.projectId)
  const bucket = useBucket(ctx)
  const set = useMutation({
    mutationFn: (on: boolean) => api.setBucketCORS(service.id, env, on),
    onSuccess: (_d, on) => qc.setQueryData<BucketInfo>(keys.bucket(service.id, env), (old) => old && { ...old, cors: on }),
  })
  const b = bucket.data
  if (notCreated(bucket.error) || b?.gone) return null
  const on = set.isPending ? set.variables : (b?.cors ?? config.bucket?.cors)
  const title = 'Browser access (CORS)'
  // It answers, and has a rule that was not set here.
  const other = on !== undefined ? undefined : b?.objects !== undefined ? 'Your own rule' : b || bucket.error ? 'Cannot check' : <Skeleton className="h-3 w-11 animate-appear" />
  return (
    <Row
      title={
        <Tooltip content="Pages on any site may use signed links to it. Every request still needs its signature.">
          <span>{title}</span>
        </Tooltip>
      }
      value={other ?? (canEdit ? undefined : on ? 'On' : 'Off')}
    >
      {canEdit && !other && <Switch label={title} checked={!!on} onChange={(next) => set.mutate(next)} />}
    </Row>
  )
}

/** A new key in place of the old one, for when it got out. */
function KeysRow({ ctx }: { ctx: ServiceContext }) {
  const { service } = ctx.node
  const env = ctx.environment.id
  const qc = useQueryClient()
  const bucket = useBucket(ctx)
  const [asking, setAsking] = useState(false)
  const reset = useMutation({
    mutationFn: () => api.resetBucketCredentials(service.id, env),
    meta: { silent: true },
    onSuccess: ({ redeployed }) => {
      void qc.invalidateQueries({ queryKey: keys.bucket(service.id, env) })
      toast.success(redeployed?.length ? `New keys: deploying ${who(redeployed)} with them` : 'The bucket has new keys')
    },
    onSettled: () => setAsking(false),
  })
  if (notCreated(bucket.error) || bucket.data?.gone) return null
  return (
    <>
      <Row title="Keys" note={reset.error && errorMessage(reset.error)} tone="danger">
        <Button size="sm" onClick={() => setAsking(true)}>
          Reset…
        </Button>
      </Row>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Reset the Keys of ${service.name}?`}
        description="The keys it has now stop working at once. The services here that use it are deployed again with the new ones; anything elsewhere needs them from you."
        confirmLabel="Reset Keys"
        loading={reset.isPending}
        onConfirm={() => reset.mutate()}
      />
    </>
  )
}

/** "api", "api and web", "api, web and worker", "5 services". */
const who = (names: string[]): string => (names.length > 3 ? pluralize(names.length, 'service') : [names.slice(0, -1).join(', '), names.at(-1)].filter(Boolean).join(' and '))
