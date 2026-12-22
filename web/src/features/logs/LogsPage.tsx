import { useNavigate } from '@tanstack/react-router'
import { useCallback, useMemo } from 'react'
import { projectLogsRoute } from '@/app/router'
import { PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'
import { openingEnvironment, useCanvas, useProject } from '@/lib/queries'
import { type Go, LogStream } from './LogStream'

/** Every service of an environment in one stream (experience.md, "Logs"; ADR 0020). */
export function LogsPage() {
  const { projectId } = projectLogsRoute.useParams()
  const search = projectLogsRoute.useSearch()
  const navigate = useNavigate({ from: projectLogsRoute.fullPath })
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env = environments.find((e) => e.id === search.env) ?? openingEnvironment(environments)
  const canvas = useCanvas(projectId, env?.id)
  const go: Go = useCallback((patch, push = false) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: !push }), [navigate])
  const services = useMemo(() => (canvas.isPending ? undefined : (canvas.data?.services ?? []).map((s) => s.service.name)), [canvas.data, canvas.isPending])

  if (project.isError) return <PageError className="h-full" title="This project could not open" message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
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
