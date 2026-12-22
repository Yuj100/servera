import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListChecks, Pause, Pencil, Play, Plus, Send, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { ActionRow, EmptyRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Done } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { MenuFacts } from '@/features/settings/MenuFacts'
import { ChannelMark } from '@/features/settings/notifications/ChannelMark'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { plainError, relativeTime } from '@/lib/format'
import { useFlash, useFresh, withViewTransition } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Environment, Webhook } from '@/lib/types'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { DeliveriesDialog } from './DeliveriesDialog'
import { WebhookDialog } from './WebhookDialog'
import { sends, titleOf } from './webhooks'

/** Where the project's events are sent: Slack, Discord, or an address of one's own. */
export function WebhooksSection({ projectId, environments }: { projectId: string; environments: Environment[] }) {
  const qc = useQueryClient()
  const key = keys.webhooks(projectId)
  const { data, error, refetch } = useQuery({ queryKey: key, queryFn: () => api.webhooks(projectId), refetchInterval: 30_000 })
  const refresh = () => void qc.invalidateQueries({ queryKey: key })
  const admin = useIsProjectAdmin(projectId)
  const [fresh, markFresh] = useFresh(2400)
  const editing = useDialog<Webhook | undefined>()
  const looking = useDialog<Webhook>()
  const deleting = useDialog<Webhook>()
  const del = useMutation({
    mutationFn: api.deleteWebhook,
    onSuccess: (_r, id) => {
      deleting.close()
      // The row leaves in place before the list is fetched again.
      withViewTransition(() => qc.setQueryData<{ webhooks: Webhook[] }>(key, (d) => d && { ...d, webhooks: d.webhooks.filter((w) => w.id !== id) }))
      refresh()
    },
  })
  if (error && !data) return <PageError message={errorMessage(error)} onRetry={() => void refetch()} />
  if (!data) return <SkeletonRows rows={3} />

  const { webhooks, catalog } = data
  const titles = webhooks.map(titleOf)
  const add = () => editing.show(undefined)
  return (
    <Group>
      {webhooks.map((w, i) => (
        <WebhookRow
          key={w.id}
          webhook={w}
          facts={sends(w, catalog, environments)}
          alike={titles.indexOf(titles[i]) !== titles.lastIndexOf(titles[i])}
          fresh={fresh === w.id}
          onChanged={refresh}
          onLook={() => looking.show(w)}
          onEdit={() => editing.show(w)}
          onDelete={() => deleting.show(w)}
        />
      ))}
      {webhooks.length === 0 ? (
        <EmptyRow
          action={
            admin && (
              <Button variant="primary" size="sm" onClick={add}>
                Add Webhook
              </Button>
            )
          }
        >
          Nothing is sent anywhere yet
        </EmptyRow>
      ) : (
        admin && (
          <ActionRow icon={<Plus />} onPress={add}>
            Add Webhook
          </ActionRow>
        )
      )}
      <WebhookDialog
        key={`edit-${editing.key}`}
        projectId={projectId}
        environments={environments}
        catalog={catalog}
        webhook={editing.item}
        open={editing.open}
        onClose={editing.close}
        onSaved={(w) => {
          markFresh(w.id)
          refresh()
        }}
      />
      {looking.item && <DeliveriesDialog key={`look-${looking.key}`} webhook={looking.item} catalog={catalog} open={looking.open} onClose={looking.close} />}
      <ConfirmDialog
        open={deleting.open}
        onOpenChange={(o) => !o && deleting.close()}
        title={`Delete ${deleting.item && titleOf(deleting.item)}?`}
        description="Nothing is sent there any more."
        confirmLabel="Delete"
        danger
        loading={del.isPending}
        onConfirm={() => deleting.item && del.mutate(deleting.item.id)}
      />
    </Group>
  )
}

/** Who receives it, and words only when it is paused or could not be reached. */
function WebhookRow({
  webhook: w,
  facts,
  alike,
  fresh,
  onChanged,
  onLook,
  onEdit,
  onDelete,
}: {
  webhook: Webhook
  /** What it sends and from where. */
  facts: string[]
  /** Another one has the same title: what it sends tells them apart. */
  alike: boolean
  fresh: boolean
  onChanged: () => void
  onLook: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  const admin = useIsProjectAdmin(w.projectId)
  const deploys = useCanDeploy(w.projectId)
  const title = titleOf(w)
  const [sent, flashSent] = useFlash(2400)
  const toggle = useMutation({ mutationFn: () => api.updateWebhook(w.id, { enabled: !w.enabled }), onSuccess: onChanged })
  const test = useMutation({
    mutationFn: () => api.testWebhook(w.id),
    onSuccess: (d) => {
      if (d.error) toast.error(`${title}: ${plainError(d.error)}`)
      else flashSent()
      onChanged()
    },
  })
  const failing = w.enabled && w.lastError
  return (
    <div style={{ viewTransitionName: `webhook-${w.id}` }} className={cn(fresh && 'animate-row-fresh')}>
      <Row
        lead={<ChannelMark kind={w.format} className={cn('size-5', !w.enabled && 'opacity-50')} />}
        title={title}
        note={failing ? plainError(w.lastError) : alike ? facts.join(' · ') : undefined}
        tone={failing ? 'danger' : undefined}
        value={test.isPending ? 'Sending…' : sent ? <Done>Delivered</Done> : !w.enabled ? 'Paused' : undefined}
        menuLabel={`More for ${title}`}
        menu={
          <>
            <MenuFacts>{[w.url, ...facts, w.lastDeliveryAt ? `Last sent ${relativeTime(w.lastDeliveryAt)}` : 'Nothing sent yet']}</MenuFacts>
            {deploys && (
              <MenuItem icon={<Send />} disabled={test.isPending} onSelect={() => test.mutate()}>
                Send a Test
              </MenuItem>
            )}
            <MenuItem icon={<ListChecks />} onSelect={onLook}>
              Deliveries…
            </MenuItem>
            {admin && (
              <>
                <MenuItem icon={<Pencil />} onSelect={onEdit}>
                  Edit…
                </MenuItem>
                <MenuItem icon={w.enabled ? <Pause /> : <Play />} onSelect={() => toggle.mutate()}>
                  {w.enabled ? 'Pause' : 'Resume'}
                </MenuItem>
                <MenuSeparator />
                <MenuItem danger icon={<Trash2 />} onSelect={onDelete}>
                  Delete…
                </MenuItem>
              </>
            )}
          </>
        }
      />
    </div>
  )
}
