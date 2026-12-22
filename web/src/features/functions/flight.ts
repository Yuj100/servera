import { useNavigate } from '@tanstack/react-router'
import { useEffect, useEffectEvent, useState } from 'react'
import { toast } from 'sonner'
import { useDeploymentLogs } from '@/lib/logStreams'
import { isInProgress } from '@/lib/status'
import type { Deployment } from '@/lib/types'
import { reasonOf } from '../service/deployment'
import type { ServiceContext } from '../service/ServicePage'

/** A deployment on its way, and how it ended for as long as that is news. */
export interface Flight {
  d?: Deployment
  /** Nothing has come of it yet. */
  up: boolean
}

/** Opens the page of a deployment of this service, where its log is. */
export function useOpenLog(ctx: ServiceContext) {
  const navigate = useNavigate()
  return (deployment: string) =>
    void navigate({ to: '/projects/$projectId', params: { projectId: ctx.projectId }, search: (prev) => ({ ...prev, service: ctx.node.service.id, deployment }) })
}

/** Follows the deployment that is on its way. `edited`: something newer waits, so a failure is told aside. */
export function useFlight(ctx: ServiceContext, edited: boolean): Flight {
  const { deployment, next } = ctx.node
  const openLog = useOpenLog(ctx)
  const flying = next ?? (deployment && isInProgress(deployment.status) ? deployment : undefined)
  const [id, setId] = useState<string>()
  const [over, setOver] = useState<string>()
  if (flying && flying.id !== id) setId(flying.id)
  const told = useDeploymentLogs(id ?? null).deployment
  const d = told && told.id === id ? told : flying
  const status = id === over ? undefined : d?.status
  useEffect(() => {
    if (status !== 'active') return
    const t = setTimeout(() => setOver(id), 2600)
    return () => clearTimeout(t)
  }, [status, id])
  const failed = status === 'failed' || status === 'crashed'
  // The pill speaks of what was written since.
  const aside = useEffectEvent(() => edited && d && toast.error(reasonOf(d), { action: { label: 'View Log', onClick: () => openLog(d.id) } }))
  useEffect(() => {
    if (failed) aside()
  }, [failed, id])
  const up = !!status && isInProgress(status)
  return { d: up || failed || status === 'active' ? d : undefined, up }
}
