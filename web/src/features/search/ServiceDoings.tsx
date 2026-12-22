import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, type RefObject } from 'react'
import { useServiceActions, type ServiceAction } from '@/features/service/serviceActions'
import { canvasQuery, openingEnvironment, projectQuery } from '@/lib/queries'
import type { CanvasService, UUID } from '@/lib/types'
import type { Deed, ServiceAt } from './lines'
import type { ProjectSearch } from '@/app/router'

type ServiceDeed = Extract<Deed, { do: 'service' }>
type Tell = (serviceId: UUID, actions: ServiceAction[]) => void

/** A service of any project, as its map has it, with the environment it is in. */
function useService(at: ServiceAt) {
  const project = useQuery(projectQuery(at.projectId))
  const environmentId = at.env ?? openingEnvironment(project.data?.environments ?? [])?.id
  const canvas = useQuery({ ...canvasQuery(at.projectId, environmentId ?? ''), enabled: !!environmentId })
  const node = canvas.data?.services.find((s) => s.service.id === at.serviceId)
  return { node, environmentId, settled: project.isError || canvas.isError || (canvas.isSuccess && !node) }
}

/**
 * Does one thing to a service the way its own page does; the questions it asks are drawn here. Once, also
 * when the service goes and comes back: what was deleted and put back is not to be deleted again.
 */
export function DoToService({ deed }: { deed: ServiceDeed }) {
  const { node, environmentId } = useService(deed.at)
  const doneRef = useRef(false)
  return node && environmentId ? <Do projectId={deed.at.projectId} environmentId={environmentId} node={node} action={deed.action} doneRef={doneRef} /> : null
}

function Do({ projectId, environmentId, node, action, doneRef }: { projectId: UUID; environmentId: UUID; node: CanvasService; action: ServiceAction['id']; doneRef: RefObject<boolean> }) {
  const elsewhere = useRouterState({
    select: ({ location: { pathname, search } }) => pathname !== `/projects/${projectId}` || ![undefined, node.service.id].includes((search as ProjectSearch).service),
  })
  const { actions, dialogs } = useServiceActions(projectId, environmentId, node, { elsewhere })
  useEffect(() => {
    if (doneRef.current) return
    doneRef.current = true
    actions.find((a) => a.id === action)?.run()
  })
  return dialogs
}

/** Says what can be done to a service now, as its own page says it; nothing is drawn. */
export function ServiceDoings({ at, tell }: { at: ServiceAt; tell: Tell }) {
  const { node, environmentId, settled } = useService(at)
  useEffect(() => {
    if (settled) tell(at.serviceId, [])
  }, [settled, at.serviceId, tell])
  return node && environmentId ? <Say projectId={at.projectId} environmentId={environmentId} node={node} tell={tell} /> : null
}

function Say({ projectId, environmentId, node, tell }: { projectId: UUID; environmentId: UUID; node: CanvasService; tell: Tell }) {
  const { actions } = useServiceActions(projectId, environmentId, node)
  const told = useRef('')
  useEffect(() => {
    const now = actions.map((a) => a.id + a.label).join()
    if (now === told.current) return
    told.current = now
    tell(node.service.id, actions)
  })
  return null
}
