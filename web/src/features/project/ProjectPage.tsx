import { useNavigate } from '@tanstack/react-router'
import { FileCode2 } from 'lucide-react'
import { toast } from 'sonner'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { MarkLoader } from '@/app/Logo'
import { projectRoute } from '@/app/router'
import { useWindowActions } from '@/app/windowActions'
import { PageError } from '@/components/ui/EmptyState'
import { errorMessage } from '@/lib/api'
import { stageStyle } from '@/lib/stage'
import { setCurrentWorkspace } from '@/lib/workspace'
import type { ServiceTab } from '@/lib/places'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { openingEnvironment, useCanvas, useProject } from '@/lib/queries'
import { ServicePanel } from '../service/ServicePanel'
import { VolumePanel } from '../volume/VolumePanel'
import { COMPOSE_HANDOFF } from '../compose/composeText'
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
  const openVolume = volumeOwner?.volumes.find((v) => v.id === search.volume)

  const setSearch = useCallback(
    (patch: Partial<typeof search>) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true }),
    [navigate],
  )
  const selectService = useCallback(
    (id: string | undefined, tab?: ServiceTab) =>
      setSearch({ service: id, tab: id ? tab : undefined, deployment: undefined, volume: undefined, terminal: undefined }),
    [setSearch],
  )
  const selectVolume = useCallback(
    (id: string | undefined) => setSearch({ volume: id, service: undefined, tab: undefined, deployment: undefined }),
    [setSearch],
  )

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && search.service && !search.volume && !isTypingTarget(e.target) && !overlayOpen()) {
        selectService(undefined)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [search.service, search.volume, selectService])

  if (project.isError) {
    return (
      <PageError className="h-full" title="This project could not open" message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
    )
  }

  return (
    <div className="absolute inset-0 flex">
      <div
        className="relative min-w-0 flex-1"
        style={stageStyle()}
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
          // The left column: changes waiting for a deploy, then the move from Railway.
          // On a phone it sits across the top, as wide as the screen.
          <div className="pointer-events-none absolute top-3 right-3 left-3 z-30 flex flex-col items-stretch gap-2 sm:top-4 sm:right-auto sm:left-4 sm:items-start">
            <PendingChangesBar
              projectId={projectId}
              environmentId={env.id}
              services={services}
            />
            <MigrationPanel
              projectId={projectId}
              environment={env}
              services={services}
              onSelect={(id) => selectService(id, 'overview')}
            />
          </div>
        )}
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
            selectedId={search.service ?? volumeOwner?.service.id}
            onSelect={(id) => selectService(id, search.tab)}
            onOpenVolume={selectVolume}
            openVolumeId={openVolume?.id}
            onCreate={add}
          />
        )}
      </div>

      {selected && env && (
        <ServicePanel
          key={`${selected.service.id}:${env.id}`}
          projectId={projectId}
          environment={env}
          node={selected}
          allServices={services}
          tab={search.tab ?? 'overview'}
          onTabChange={(tab) => setSearch({ tab, deployment: undefined })}
          terminal={!!search.terminal}
          onTerminalChange={(terminal) => setSearch({ terminal: terminal || undefined })}
          deploymentId={search.deployment}
          onDeploymentChange={(id) => setSearch({ deployment: id })}
          onClose={() => selectService(undefined)}
          onSelectService={(id) => selectService(id, 'overview')}
        />
      )}

      {openVolume && volumeOwner && env && (
        <VolumePanel
          key={openVolume.id}
          projectId={projectId}
          environment={env}
          node={volumeOwner}
          volume={openVolume}
          onClose={() => selectVolume(undefined)}
          onOpenService={() => selectService(volumeOwner.service.id, 'overview')}
        />
      )}

    </div>
  )
}

