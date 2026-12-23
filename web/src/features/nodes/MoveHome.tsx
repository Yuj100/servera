import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Dot, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyInline } from '@/components/ui/CopyField'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import { noIdentity } from '@/lib/identity'
import { keys, meQuery } from '@/lib/queries'
import type { ClusterNode, HomeInfo, NodeNames } from '@/lib/types'
import { Identity } from '../settings/Identity'
import { Step } from '../settings/updates/Steps'
import { useHome, useNodeNames } from './useHome'
import { addressNote, cancellable, failedLately, kinds, moveSteps, moving, opensTo } from './home'

/** Asks whether Servera moves to this server, or says what keeps it from that. */
export function MoveHomeDialog({ node: n, open, close }: { node: ClusterNode; open: boolean; close: () => void }) {
  const qc = useQueryClient()
  const [id, setId] = useState(noIdentity)
  const check = useQuery({ queryKey: keys.homeCheck(n.id), queryFn: () => api.checkHome(n.id), enabled: open, staleTime: 0, gcTime: 0, refetchOnWindowFocus: false })
  const move = useMutation({
    mutationFn: () => api.moveHome(n.id, id.password, id.code),
    meta: { silent: true }, // shown in the dialog
    onSuccess: async () => {
      await qc.refetchQueries({ queryKey: keys.home, exact: true })
      close()
    },
  })
  const drop = useMutation({ mutationFn: () => api.deleteHomeCopy(n.id), meta: { silent: true }, onSuccess: () => void qc.invalidateQueries({ queryKey: keys.home }) })
  const opens = opensTo(useQuery(meQuery).data?.door, useHome().home?.url)
  const c = check.data
  const failure = check.error ?? drop.error
  if (!c || c.problems.length > 0) {
    return (
      <DialogRoot open={open} onOpenChange={(o) => !o && close()}>
        <DialogContent title={c ? `Servera Cannot Move to ${n.name} Yet` : `Move Servera to ${n.name}?`}>
          {c ? (
            <Group>
              {c.problems.map((p) => (
                <Row key={p} whole lead={<Dot tone="warning" />} title={p} />
              ))}
            </Group>
          ) : (
            !failure && <SkeletonRows rows={2} />
          )}
          {failure && <ErrorState message={errorMessage(failure)} />}
          <DialogFooter>
            <DialogCancel onClick={close} />
            {c?.copyThere ? (
              <Button variant="danger" loading={drop.isPending || check.isFetching} onClick={() => drop.mutate()}>
                Delete Old Copy
              </Button>
            ) : (
              (c || failure) && (
                <Button variant="primary" loading={check.isFetching} onClick={() => void check.refetch()}>
                  Check Again
                </Button>
              )
            )}
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    )
  }
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && close()}
      title={`Move Servera to ${n.name}?`}
      description={`The dashboard, accounts, secrets and buckets go there, and are away for a moment. Your apps keep running where they are.${c.waitsFor.length ? ` It starts now and waits for ${c.waitsFor.join(', ')}.` : ''}`}
      confirmLabel="Move"
      loading={move.isPending}
      onConfirm={() => move.mutate()}
    >
      {opens && (
        <p className="text-body leading-relaxed text-fg-muted">
          Your apps and the dashboard then open to everyone at <span className="font-medium text-fg">{opens}</span>. The dashboard asks for a sign-in.
        </p>
      )}
      <Identity value={id} onChange={setId} />
      {move.error && <ErrorState message={errorMessage(move.error)} />}
    </ConfirmDialog>
  )
}

/** The move on the pages of the two servers it is about, until it has come through. */
export function HomeMoveRows({ node: n, home, away, onAgain }: { node: ClusterNode; home: HomeInfo; away: boolean; onAgain: () => void }) {
  const qc = useQueryClient()
  const cancel = useMutation({ mutationFn: api.cancelHomeMove, onSettled: () => void qc.invalidateQueries({ queryKey: keys.home }) })
  const m = home.move
  // It ticks off its last step before it leaves.
  const [saw, see] = useState<string>()
  if (m && moving(home) && saw !== m.attempt) see(m.attempt)
  const a = home.address
  const through = a && n.id === home.nodeId && (
    <Group>
      <Row whole lead={<Dot tone={a.problem ? 'warning' : 'neutral'} className={a.problem ? undefined : 'animate-pulse-dot'} />} title={`Visitors still come in through ${a.through}`} note={addressNote(a)} />
    </Group>
  )
  if (!m || (n.id !== m.toId && n.id !== m.fromId)) return through
  if (failedLately(m) && home.nodeId !== m.toId) {
    if (n.id !== m.toId) {
      return (
        <>
          <Group>
            <Row whole lead={<Dot tone="danger" />} title={`Servera did not move to ${m.toName}`} note={m.error} to={{ to: '/servers/$serverId', params: { serverId: m.toId } }} />
          </Group>
          {through}
        </>
      )
    }
    return (
      <Group>
        <Row whole lead={<Dot tone="danger" />} title={`Servera did not move here, and runs on ${m.fromName}`} note={m.error}>
          <Button size="sm" onClick={onAgain}>
            Try Again
          </Button>
        </Row>
      </Group>
    )
  }
  if (m.state !== 'running' && !(m.state === 'done' && saw === m.attempt)) return through
  // While it is under way its steps say how far it is; what is left of the address comes after.
  return (
    <Group
      title={m.state === 'done' ? `Servera Runs on ${m.toName}` : `Moving Servera to ${m.toName}`}
      action={
        cancellable(m) &&
        !away && (
          <Button size="sm" loading={cancel.isPending} onClick={() => cancel.mutate()}>
            Cancel
          </Button>
        )
      }
    >
      {moveSteps(m, away).map((s) => (
        <Step key={s.name} state={s.state} value={s.value} note={s.note}>
          {s.name}
        </Step>
      ))}
      {m.state === 'done' && <Row title={`What is left on ${m.fromName}`} to={{ to: '/servers/$serverId', params: { serverId: m.fromId } }} />}
    </Group>
  )
}

/** What still leads to a server that Servera moved away from, or that was emptied, and Servera's old copy there. */
export function FormerHome({ node: n, home, emptied }: { node: ClusterNode; home: HomeInfo; emptied: boolean }) {
  const qc = useQueryClient()
  const former = home.former.includes(n.id) && home.nodeId !== n.id
  const copy = home.copies.some((c) => c.nodeId === n.id)
  const names = useNodeNames(n.id, former || emptied)
  const drop = useDialog()
  const remove = useMutation({
    mutationFn: () => api.deleteHomeCopy(n.id),
    meta: { silent: true }, // shown in the dialog
    onSuccess: async () => {
      await qc.refetchQueries({ queryKey: keys.home, exact: true })
      drop.close()
    },
  })
  const point = useMutation({ mutationFn: () => api.pointNodeNames(n.id), onSuccess: (now) => qc.setQueryData(keys.nodeNames(n.id), now) })
  if (!former && !copy && !emptied) return null
  const list = names.data
  const own = !!list?.names.some((v) => v.cloudflare)
  return (
    <>
      {!!list && list.names.length + list.unread.length > 0 && (
        <Group
          title="Names That Lead Here"
          action={
            own ? (
              <Button size="sm" loading={point.isPending} onClick={() => point.mutate()}>
                Point to {list.toName}
              </Button>
            ) : (
              list.to &&
              list.names.length > 0 && (
                <span className="flex items-center text-caption text-fg-muted tabular-nums">
                  <span className="max-sm:hidden">Point them to&nbsp;</span>
                  {list.to} <CopyInline value={list.to} label={`Copy ${list.to}`} />
                </span>
              )
            )
          }
        >
          <NameRows names={list} />
        </Group>
      )}
      {copy && (
        <Group>
          <Row title="Servera’s copy from before the move">
            <Button size="sm" disabled={!n.online} onClick={() => drop.show()}>
              Delete…
            </Button>
          </Row>
        </Group>
      )}
      <ConfirmDialog
        key={drop.key}
        open={drop.open}
        onOpenChange={(o) => !o && drop.close()}
        title={`Delete the Copy on ${n.name}?`}
        description={`It is everything Servera had here when it moved to ${home.name}. After that the way back is a move back.`}
        confirmLabel="Delete"
        danger
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      >
        {remove.error && <ErrorState message={errorMessage(remove.error)} />}
      </ConfirmDialog>
    </>
  )
}

/** The records that lead to a server: what each is for, and what it says now. */
function NameRows({ names }: { names: NodeNames }) {
  return (
    <>
      {names.names.map((v) => (
        <Row key={v.record + v.type + v.value} title={v.record} note={v.kind === 'domain' ? undefined : kinds[v.kind]} value={v.value ? `${v.type} ${v.value}` : 'Behind Cloudflare: change it there'} />
      ))}
      {names.unread.map((record) => (
        <Row key={record} title={record} value="Could not be looked up" />
      ))}
    </>
  )
}
