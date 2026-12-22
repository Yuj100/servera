import { useNavigate } from '@tanstack/react-router'
import { FileCode2 } from 'lucide-react'
import { toast } from 'sonner'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { MarkLoader } from '@/app/Logo'
import { projectRoute, type ProjectSearch } from '@/app/router'
import { useWindowActions } from '@/app/windowActions'
import { PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'
import { stageStyle } from '@/lib/stage'
import { setCurrentWorkspace } from '@/lib/workspace'
import type { ServiceTab } from '@/lib/places'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { openingEnvironment, useCanvas, useProject } from '@/lib/queries'
import { ServicePage } from '../service/ServicePage'
import { VolumePage } from '../volume/VolumePage'
import { COMPOSE_HANDOFF } from '../compose/composeText'
import { Approach } from './Approach'
import { MigrationPanel } from './MigrationPanel'
import { PendingChangesBar } from './PendingChangesBar'
import { ProjectCanvas } from './ProjectCanvas'

export function ProjectPage() {
  const { projectId } = projectRoute.useParams()
  const search = projectRoute.useSearch()
  const navigate = useNavigate({ from: projectRoute.fullPath })
  const project = useProject(projectId)
  // Opening a project follows it into its workspace, so going back lists it with its neighbours.
  const workspaceId = project.data?.project.workspaceId
  useEffect(() => {
    if (workspaceId) setCurrentWorkspace(workspaceId)
  }, [workspaceId])
  const { add } = useWindowActions()
  const [dropping, setDropping] = useState(false)

  const environments = useMemo(() => project.data?.environments ?? [], [project.data])
  const env =
    environments.find((e) => e.id === search.env) ?? openingEnvironment(environments)
  const canvas = useCanvas(projectId, env?.id)
  const services = useMemo(() => canvas.data?.services ?? [], [canvas.data])
  const selected = services.find((s) => s.service.id === search.service)
  const volumeOwner = search.volume ? services.find((s) => s.volumes.some((v) => v.id === search.volume)) : undefined
  const volume = volumeOwner?.volumes.find((v) => v.id === search.volume)

  const envParam = search.env
  // Coming closer is a step in the browser's history, so Back returns to the map; a change of place is not.
  const go = useCallback(
    (to: Partial<ProjectSearch>) => void navigate({ search: { env: envParam, ...to } }),
    [navigate, envParam],
  )
  const set = useCallback(
    (patch: Partial<ProjectSearch>, replace = true) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace }),
    [navigate],
  )
  const back = useCallback(() => go({}), [go])
  const openService = useCallback((id: string, tab?: ServiceTab) => go({ service: id, tab }), [go])
  const openVolume = useCallback((id: string) => go({ volume: id }), [go])
  const stage = useRef<HTMLDivElement>(null)
  const openKey = volume ? `volume:${volume.id}` : selected ? `service:${selected.service.id}` : undefined

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && openKey && !isTypingTarget(e.target) && !overlayOpen()) back()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [openKey, back])

  if (project.isError) {
    return (
      <PageError className="h-full" title="This project could not open" message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
    )
  }

  return (
    <div className="absolute inset-0 overflow-hidden">
      <div
        ref={stage}
        className="absolute inset-0"
        style={stageStyle()}
        inert={!!openKey}
        onDragOver={(e) => {
          if (!env || !Array.from(e.dataTransfer.items).some((i) => i.kind === 'file')) return
          e.preventDefault()
          setDropping(true)
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as globalThis.Node | null)) setDropping(false)
        }}
        onDrop={(e) => {
          setDropping(false)
          const f = e.dataTransfer.files[0]
          if (!f) return
          e.preventDefault()
          if (!/\.ya?ml$/i.test(f.name)) {
            toast.error('Drop a Compose file (.yml or .yaml) to import its services')
            return
          }
          // The import page previews it; nothing is created until Import there.
          void f.text().then((text) => {
            sessionStorage.setItem(COMPOSE_HANDOFF, text)
            void navigate({ to: '/import/compose', search: { project: projectId } })
          })
        }}
      >
        {dropping && (
          <div className="pointer-events-none absolute inset-3 z-40 flex items-center justify-center rounded-panel bg-[color-mix(in_srgb,var(--accent)_7%,transparent)] shadow-[inset_0_0_0_2px_var(--accent)] animate-fade-in">
            <div className="flex items-center gap-3 rounded-card bg-material px-5 py-3.5 shadow-float backdrop-blur-xl">
              <FileCode2 className="size-5 text-accent" aria-hidden />
              <div>
                <p className="text-lead font-semibold">Drop a Compose file</p>
                <p className="text-caption text-fg-muted">Its services are previewed here before anything is created</p>
              </div>
            </div>
          </div>
        )}
        {env && (
          <div className="pointer-events-none absolute top-16 right-3 left-3 z-20 flex flex-col items-stretch sm:right-auto sm:left-4 sm:items-start">
            <MigrationPanel projectId={projectId} environment={env} services={services} onSelect={openService} />
          </div>
        )}
        {env && <PendingChangesBar projectId={projectId} environmentId={env.id} services={services} />}
        {canvas.isError ? (
          <PageError className="h-full" message={errorMessage(canvas.error)} onRetry={() => void canvas.refetch()} />
        ) : !canvas.data || !env ? (
          <MarkLoader label="Loading canvas" />
        ) : (
          <ProjectCanvas
            projectId={projectId}
            environmentId={env.id}
            services={services}
            connections={canvas.data?.connections ?? []}
            onOpen={openService}
            onOpenVolume={openVolume}
            onCreate={add}
          />
        )}
      </div>

      <Approach openKey={openKey} stage={stage}>
        {volume && volumeOwner && env ? (
          <VolumePage
            key={volume.id}
            projectId={projectId}
            environment={env}
            node={volumeOwner}
            volume={volume}
            tab={search.tab}
            onClose={back}
            onOpenService={() => openService(volumeOwner.service.id)}
          />
        ) : selected && env ? (
          <ServicePage
            key={`${selected.service.id}:${env.id}`}
            projectId={projectId}
            environment={env}
            node={selected}
            allServices={services}
            tab={search.tab}
            onTabChange={(tab) => set({ tab, deployment: undefined })}
            terminal={!!search.terminal}
            onTerminalChange={(terminal) => set({ terminal: terminal || undefined })}
            deploymentId={search.deployment}
            onDeploymentChange={(id) => set({ deployment: id }, !id)}
            onClose={back}
            onSelectService={openService}
          />
        ) : null}
      </Approach>
    </div>
  )
}
