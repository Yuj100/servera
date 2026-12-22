import { useQuery } from '@tanstack/react-query'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { api } from '@/lib/api'
import { keys, useIsAdmin, useNeeds, useNodes } from '@/lib/queries'
import type { ClusterNode, UpgradeInfo } from '@/lib/types'
import { updatingNow, type Told } from './node'

const COUNT = 'servera.servers'

/** Every server in full: what its administrator is told (others learn only the names). */
export function useServers() {
  const nodes = useNodes()
  const list = nodes.data?.filter((n): n is ClusterNode => 'capacity' in n)
  const count = list?.length
  // How many there are tells what to show while they are read the next time.
  useEffect(() => {
    if (count) localStorage.setItem(COUNT, String(count))
  }, [count])
  return { ...nodes, list }
}

export const lastCount = () => Number(localStorage.getItem(COUNT)) || 1

/** What Servera tells about them: which one is being updated, and what the one list knows. */
export function useTold(): Told & { upgrade?: UpgradeInfo; ready: boolean } {
  const isAdmin = useIsAdmin()
  const needs = useNeeds()
  const upgrade = useQuery({ queryKey: keys.upgrade, queryFn: api.upgradeInfo, enabled: isAdmin, refetchInterval: (q) => (q.state.data?.nodesRunning ? 3000 : 30_000) })
  // A page waits for the list once, so that nothing moves down when it comes; not for one that fails.
  return { rows: needs.data?.rows, updating: updatingNow(upgrade.data), upgrade: upgrade.data, ready: !needs.isPending || needs.failureCount > 0 }
}

/** The Add Server dialog is part of the address (#add), so that Search, Add and a guide can open it. */
export function useAddServer() {
  const navigate = useNavigate()
  const open = useRouterState({ select: (s) => s.location.hash === 'add' })
  const onOpenChange = (on: boolean) => void navigate({ to: '.', hash: on ? 'add' : '', replace: true })
  return { open, onOpenChange, add: () => onOpenChange(true) }
}
