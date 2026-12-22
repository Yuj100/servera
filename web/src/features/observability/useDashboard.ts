import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { BlockKind, DashboardBlock, UUID } from '@/lib/types'
import { added, drawsItself, standard, titleOf } from './dashboard'

type Saved = { blocks: DashboardBlock[] }
/** How long Undo is offered, in ms: longer than a message is, since it is read and then decided on. */
const OFFERED = 8000
/** Begins the id of every message that offers a removed chart back. */
const UNDO = 'undo-chart-'
const ids = (blocks: DashboardBlock[]) => blocks.map((b) => b.id).join('\n')

/**
 * What stands on the environment's Health. Every change is saved as it is made and shown at once; one
 * that cannot be saved goes back. `domains`: whether anything here can be asked for over the web.
 */
export function useDashboard(projectId: UUID, envId: UUID, domains: boolean) {
  const qc = useQueryClient()
  const key = keys.dashboard(projectId, envId)
  const saved = useQuery({ queryKey: key, queryFn: () => api.dashboard(projectId, envId) })
  const save = useMutation({
    mutationKey: key,
    // One after the other, so that the last one made is the one that stays.
    scope: { id: key.join(' ') },
    mutationFn: ({ blocks }: { blocks: DashboardBlock[]; before: Saved | undefined; undo?: string }) => api.saveDashboard(projectId, envId, blocks),
    onError: (_e, { before, undo }) => {
      qc.setQueryData(key, before)
      // It is undone already.
      if (undo) toast.dismiss(undo)
    },
    onSettled: () => (qc.isMutating({ mutationKey: key }) === 1 ? qc.invalidateQueries({ queryKey: key }) : undefined),
  })

  const read = () => qc.getQueryData<Saved>(key)
  /** `undo`: the message that offers to take it back. */
  const put = (blocks: DashboardBlock[], undo?: string) => {
    const before = read()
    void qc.cancelQueries({ queryKey: key })
    qc.setQueryData<Saved>(key, { blocks })
    save.mutate({ blocks, before, undo })
  }
  const shown = (blocks: DashboardBlock[]) => (drawsItself(blocks) ? standard(domains) : blocks)
  /** Changes what stands there now, which is what it draws by itself until something was arranged. */
  const change = (next: (now: DashboardBlock[]) => DashboardBlock[], undo?: string) => put(next(shown(read()?.blocks ?? [])), undo)

  const data = saved.data
  return {
    blocks: useMemo(() => (data ? (drawsItself(data.blocks) ? standard(domains) : data.blocks) : undefined), [data, domains]),
    arranged: !!data && !drawsItself(data.blocks),
    error: data ? null : saved.error,
    retry: () => void saved.refetch(),
    change,
    add: (kind: BlockKind): string => {
      const block = added(shown(read()?.blocks ?? []), kind)
      change((now) => [...now, block])
      return block.id
    },
    remove: (block: DashboardBlock) => {
      const before = read()?.blocks ?? []
      const at = shown(before).findIndex((b) => b.id === block.id)
      const undo = `${UNDO}${block.id}`
      change((now) => now.filter((b) => b.id !== block.id), undo)
      const after = ids(read()?.blocks ?? [])
      toast(`${titleOf(block)} removed`, {
        id: undo,
        duration: OFFERED,
        action: {
          label: 'Put Back',
          // Everything as it was, or only this one when more was changed since. Default Charts may have brought it back already.
          onClick: () => (ids(read()?.blocks ?? []) === after ? put(before) : change((now) => (now.some((b) => b.id === block.id) ? now : [...now.slice(0, at), block, ...now.slice(at)]))),
        },
      })
    },
    reset: () => {
      const before = read()?.blocks ?? []
      // What was removed from the arrangement that goes has no place to be put back in.
      for (const { id } of toast.getToasts()) if (String(id).startsWith(UNDO)) toast.dismiss(id)
      put([], 'undo-default')
      toast('Default charts are back', { id: 'undo-default', duration: OFFERED, action: { label: 'Put Back', onClick: () => put(before) } })
    },
  }
}

export type Dashboard = ReturnType<typeof useDashboard>
