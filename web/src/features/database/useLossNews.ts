import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'
import { toast } from 'sonner'
import type { DataLoss } from '@/lib/types'
import type { ServiceContext } from '../service/ServicePage'

/** What was watched to its end is said once: the row changes, or leaves without a word. */
export function useLossNews({ projectId, environment, node }: ServiceContext, all: readonly DataLoss[] | undefined) {
  const navigate = useNavigate()
  const before = useRef<readonly DataLoss[]>([])
  const id = node.service.id
  useEffect(() => {
    for (const l of all ?? []) {
      if (l.serviceId !== id && l.copy?.serviceId !== id) continue
      const was = before.current.find((x) => x.id === l.id)
      const copy = l.copy?.serviceId
      if (was?.copy?.state === 'preparing' && l.copy?.state === 'ready' && copy && l.serviceId === id) {
        toast.success(l.title.startsWith('The ') ? 'It is open again in a copy' : 'The tables are open again in a copy', { action: { label: 'Open the Copy', onClick: () => void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: environment.id, service: copy } }) } })
      }
      if (was?.bringBack?.state === 'running' && l.bringBack?.state === 'done') toast.success(l.title.startsWith('The ') ? `It is back in ${l.service}` : `The tables are back in ${l.service}`, { description: l.bringBack.detail || undefined })
    }
    if (all) before.current = all
  }, [all, navigate, projectId, environment.id, id])
}
