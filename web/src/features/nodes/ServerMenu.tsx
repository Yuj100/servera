import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Ban, BrushCleaning, CircleArrowUp, CircleCheck, Ellipsis, Info, Plus, SquareTerminal, Trash2, Truck } from 'lucide-react'
import { Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { useDialog, type DialogState } from '@/lib/dialog'
import { pluralize } from '@/lib/format'
import { withViewTransition } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { ClusterNode, DrainResult, NodeContents, NodeSummary, NodeVolume } from '@/lib/types'
import { JoinDialog } from './AddServerDialog'
import { DetailsDialog } from './DetailsDialog'

/** What can be done with a server, behind ⋯, and the dialogs that ask or show. */
export function ServerMenu({
  node: n,
  others,
  contents,
  behind,
  move,
  onFreeSpace,
  onAdd,
  onRemoved,
}: {
  node: ClusterNode
  /** The servers there are besides this one. */
  others: ClusterNode[]
  contents: NodeContents | undefined
  /** There is a newer Servera for it. */
  behind: boolean
  /** Asked for by a problem on the page as well. */
  move: DialogState<void>
  onFreeSpace: () => void
  /** Offered where there is no list to add one to. */
  onAdd?: () => void
  /** Leaves its page. */
  onRemoved: () => Promise<void>
}) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const details = useDialog()
  const join = useDialog()
  const remove = useDialog()
  const refresh = () => void qc.invalidateQueries({ queryKey: keys.nodes })
  const takes = useMutation({
    mutationFn: (schedulable: boolean) => api.updateNode(n.id, { schedulable }),
    onSuccess: refresh,
  })
  const joining = n.status === 'pending'
  return (
    <>
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label={`More for ${n.name}`} tooltip={false} className="bg-surface-2 hover:bg-surface-3">
            <Ellipsis className="size-[18px]" />
          </IconButton>
        </MenuTrigger>
        <MenuContent>
          {!joining && (
            <>
              <MenuItem icon={<Info />} onSelect={details.show}>
                Details
              </MenuItem>
              <MenuItem icon={<BrushCleaning />} disabled={!n.online} onSelect={onFreeSpace}>
                Free Up Space
              </MenuItem>
              {behind && (
                <MenuItem icon={<CircleArrowUp />} onSelect={() => void navigate({ to: '/settings/$pane', params: { pane: 'updates' } })}>
                  Update…
                </MenuItem>
              )}
              {(others.length > 0 || !n.schedulable) && (
                <>
                  <MenuSeparator />
                  <MenuItem icon={n.schedulable ? <Ban /> : <CircleCheck />} disabled={takes.isPending} onSelect={() => takes.mutate(!n.schedulable)}>
                    {n.schedulable ? 'Stop Taking New Services' : 'Take New Services'}
                  </MenuItem>
                </>
              )}
              {others.length > 0 && (
                <MenuItem icon={<Truck />} onSelect={move.show}>
                  Move Services Away…
                </MenuItem>
              )}
            </>
          )}
          {!n.controlPlane && (
            <MenuItem icon={<SquareTerminal />} onSelect={join.show}>
              New Join Command…
            </MenuItem>
          )}
          {onAdd && (
            <>
              <MenuSeparator />
              <MenuItem icon={<Plus />} onSelect={onAdd}>
                Add Server…
              </MenuItem>
            </>
          )}
          {!n.controlPlane && (
            <>
              <MenuSeparator />
              <MenuItem icon={<Trash2 />} danger onSelect={remove.show}>
                Remove…
              </MenuItem>
            </>
          )}
        </MenuContent>
      </MenuRoot>

      <DetailsDialog node={n} open={details.open} onOpenChange={(o) => !o && details.close()} />
      <MoveDialog key={`move${move.key}`} node={n} contents={contents} open={move.open} close={move.close} />
      <NewJoinCommand key={`join${join.key}`} node={n} open={join.open} close={join.close} />
      <RemoveDialog key={`remove${remove.key}`} node={n} contents={contents} canMove={others.length > 0} open={remove.open} close={remove.close} onMove={move.show} onRemoved={onRemoved} />
    </>
  )
}

/** Moves what can move by itself, then names what stays: databases, whose data moves with them one by one. */
function MoveDialog({ node: n, contents, open, close }: { node: ClusterNode; contents: NodeContents | undefined; open: boolean; close: () => void }) {
  const qc = useQueryClient()
  const move = useMutation({
    mutationFn: () => api.drainNode(n.id),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.nodes })
      void qc.invalidateQueries({ queryKey: keys.nodeContents(n.id) })
      void qc.invalidateQueries({ queryKey: keys.allCanvases })
    },
  })
  if (move.data) {
    return (
      <DialogRoot open={open} onOpenChange={(o) => !o && close()}>
        <DialogContent
          title={moved(move.data)}
          description={move.data.needsVolumeMove.length ? 'These keep data here. Move them one by one: the data is copied first.' : 'Nothing new starts here until you let it.'}
        >
          <Staying names={move.data.needsVolumeMove} volumes={contents?.volumes ?? []} />
          <DialogFooter>
            <Button variant="primary" onClick={close}>
              Done
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    )
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={`Move Services Away From ${n.name}?`}
      description="They are deployed on your other servers, and it takes no new ones. Services with a volume stay: you move those one by one, with their data."
      confirmLabel="Move"
      loading={move.isPending}
      onConfirm={() => move.mutate()}
    >
      {move.error && <ErrorState message={errorMessage(move.error)} />}
    </ConfirmDialog>
  )
}

const moved = (r: DrainResult) => (r.moved.length ? `${pluralize(r.moved.length, 'service')} ${r.moved.length === 1 ? 'is' : 'are'} moving` : 'Nothing could move by itself')

/** The services that keep data here, each leading to where it is moved. */
function Staying({ names, volumes }: { names: string[]; volumes: NodeVolume[] }) {
  const rows = names.flatMap((name) => volumes.filter((v) => v.serviceId && v.serviceName === name))
  const once = rows.filter((v, i) => rows.findIndex((o) => o.serviceId === v.serviceId && o.environmentId === v.environmentId) === i)
  const unknown = names.filter((name) => !once.some((v) => v.serviceName === name))
  if (names.length === 0) return null
  return (
    <Group>
      {once.map((v) => (
        <Row
          key={`${v.serviceId}${v.environmentId}`}
          title={
            <>
              {v.serviceName} <span className="font-normal text-fg-muted">{v.projectName}</span>
            </>
          }
          to={{ to: '/projects/$projectId', params: { projectId: v.projectId }, search: { env: v.environmentId, service: v.serviceId ?? undefined, tab: 'settings', section: 'scale' } }}
        />
      ))}
      {unknown.map((name) => (
        <Row key={name} title={name} />
      ))}
    </Group>
  )
}

/** A new join command replaces the one before it: asked first, then shown once. */
function NewJoinCommand({ node: n, open, close }: { node: ClusterNode; open: boolean; close: () => void }) {
  const issue = useMutation({
    mutationFn: () => api.rotateNodeToken(n.id),
    // The dialog shows a failure itself.
    meta: { silent: true },
  })
  if (issue.data) {
    return (
      <DialogRoot open={open} onOpenChange={(o) => !o && close()}>
        <JoinDialog join={issue.data} close={close} />
      </DialogRoot>
    )
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={`New Join Command for ${n.name}?`}
      description={n.status === 'pending' ? 'The one before it stops working.' : 'For when the machine was installed anew. What runs on it now loses its connection at once.'}
      confirmLabel="Show"
      loading={issue.isPending}
      onConfirm={() => issue.mutate()}
    >
      {issue.error && <ErrorState message={errorMessage(issue.error)} />}
    </ConfirmDialog>
  )
}

function RemoveDialog({
  node: n,
  contents,
  canMove,
  open,
  close,
  onMove,
  onRemoved,
}: {
  node: ClusterNode
  contents: NodeContents | undefined
  canMove: boolean
  open: boolean
  close: () => void
  onMove: () => void
  onRemoved: () => Promise<void>
}) {
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api.deleteNode(n.id),
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: async () => {
      close()
      await onRemoved()
      // Its row leaves in place, before the list is read again.
      withViewTransition(() => qc.setQueryData<(NodeSummary | ClusterNode)[]>(keys.nodes, (list) => list?.filter((x) => x.id !== n.id)))
      void qc.invalidateQueries({ queryKey: keys.nodes })
    },
  })
  const services = contents?.services.length ?? 0
  const volumes = contents?.volumes.length ?? 0
  const holds = [services && pluralize(services, 'service'), volumes && pluralize(volumes, 'volume')].filter(Boolean).join(' and ')
  if (holds && canMove) {
    return (
      <ConfirmDialog
        open={open}
        onOpenChange={(o) => !o && close()}
        title={`${n.name} is still in use`}
        description={`${holds} ${services + volumes === 1 ? 'is' : 'are'} on it. Move them to your other servers first.`}
        confirmLabel="Move Services…"
        onConfirm={() => {
          close()
          onMove()
        }}
      />
    )
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={`Remove ${n.name}?`}
      description="It leaves this Servera. It can come back later with a new join command."
      confirmLabel="Remove"
      danger
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
    >
      {remove.error && <ErrorState message={errorMessage(remove.error)} />}
    </ConfirmDialog>
  )
}
