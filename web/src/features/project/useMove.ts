import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '@/lib/api'
import { keys, useIsAdmin } from '@/lib/queries'
import type { Migration, MigrationEnv, UUID } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'

/** Who may do what: a switch also changes DNS through the installation's Cloudflare account. */
export function useMoveRights() {
  const switches = useIsAdmin()
  const role = useWorkspace().current?.role
  return { manages: switches || role === 'owner' || role === 'admin', switches }
}

/** A change of the move: every answer of the API is the whole of it. */
export function useMoveChange<T>(projectId: UUID, fn: (v: T) => Promise<Migration | undefined>, onDone: () => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSuccess: (m) => {
      if (m) qc.setQueryData(keys.migration(projectId), m)
      onDone()
    },
  })
}

/** Copies databases from Railway: all of them, or only some. */
export function useCopyData(projectId: UUID, env: MigrationEnv, onDone: () => void) {
  return useMoveChange(
    projectId,
    async ({ only = [], token }: { only?: string[]; token?: string }) => {
      if (only.length === 0) return api.copyFromRailway(projectId, env.environmentId, { token })
      let m: Migration | undefined
      for (const serviceId of only) m = await api.copyFromRailway(projectId, env.environmentId, { serviceId, token })
      return m
    },
    onDone,
  )
}

/** What is typed into a question; it is empty each time the question opens. */
export function useTyped(open: boolean) {
  const [value, setValue] = useState('')
  const [was, setWas] = useState(open)
  if (open !== was) {
    setWas(open)
    if (open) setValue('')
  }
  return [value, setValue] as const
}
