import { useMemo } from 'react'
import { useProjects } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'

export interface Choice {
  id: string
  name: string
  /** Which workspace it is in, where there are several. */
  where?: string
}

/** The projects an extension can be given, with those it has: one of those may be hidden from who is looking. */
export function useProjectChoices(has: ReadonlyArray<{ id: string; name: string }> = none): { all: Choice[]; loading: boolean; error: unknown } {
  const { data, isPending, error } = useProjects()
  const { workspaces } = useWorkspace()
  const all = useMemo(() => {
    const seen = (data ?? []).map((p) => ({ id: p.id, name: p.name, where: workspaces.length > 1 ? workspaces.find((w) => w.id === p.workspaceId)?.name : undefined }))
    const others = has.filter((h) => !seen.some((s) => s.id === h.id))
    return [...seen, ...others].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  }, [data, workspaces, has])
  return { all, loading: isPending, error: data ? undefined : error }
}

const none: never[] = []
