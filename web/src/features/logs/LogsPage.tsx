import { useNavigate } from '@tanstack/react-router'
import { useCallback, useMemo } from 'react'
import { projectLogsRoute } from '@/app/router'
import { environmentAt, useCanvas, useProject } from '@/lib/queries'
import { useInstead } from '../project/useInstead'
import { type Go, LogStream } from './LogStream'

/** Every service of an environment in one stream (experience.md, "Logs"; ADR 0020). */
export function LogsPage() {
  const { projectId } = projectLogsRoute.useParams()
  const search = projectLogsRoute.useSearch()
  const navigate = useNavigate({ from: projectLogsRoute.fullPath })
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env = environmentAt(environments, search.env)
  const canvas = useCanvas(projectId, env?.id)
  const go: Go = useCallback((patch, push = false) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: !push }), [navigate])
  const services = useMemo(() => (canvas.isPending ? undefined : (canvas.data?.services ?? []).map((s) => s.service.name)), [canvas.data, canvas.isPending])

  const instead = useInstead(projectId, search.env)
  if (instead) return instead
  if (!env) return null
  return (
    <LogStream
      key={env.id}
      projectId={projectId}
      envId={env.id}
      services={services}
      replicas={!!canvas.data?.services.some((s) => (s.replicas?.length ?? 0) > 1)}
      place={search}
      go={go}
      name={`${project.data!.project.slug}-${env.slug}`}
    />
  )
}
