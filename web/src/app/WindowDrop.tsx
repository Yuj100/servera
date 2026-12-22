import { useNavigate } from '@tanstack/react-router'
import { FolderUp } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { DropReview } from '@/features/add/drop/DropReview'
import { useDrop } from '@/features/add/drop/useDrop'
import { COMPOSE_HANDOFF } from '@/features/compose/composeText'
import { dropped } from '@/lib/pack'
import { useProject } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'

/**
 * A folder dropped anywhere goes online: into the project that is open, or into a new one. While it is
 * held over the window, one line says so. Whoever may not add anything is not offered it.
 */
export function WindowDrop({ projectId, environmentId }: { projectId?: string; environmentId?: string }) {
  const navigate = useNavigate()
  const project = useProject(projectId ?? '').data?.project
  const { current, workspaces } = useWorkspace()
  const workspace = projectId ? workspaces.find((w) => w.id === project?.workspaceId) : current
  const may = workspace?.role !== 'viewer'
  const workspaceId = projectId ? undefined : current?.id
  const drop = useDrop(useMemo(() => ({ projectId, environmentId, workspaceId }), [projectId, environmentId, workspaceId]))
  const [over, setOver] = useState(false)
  // Moving over a child leaves the parent: only the last leave counts.
  const depth = useRef(0)
  const { open } = drop

  useEffect(() => {
    const files = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files')
    const enter = (e: DragEvent) => {
      if (!files(e)) return
      depth.current++
      setOver(may)
    }
    const move = (e: DragEvent) => {
      // A field or a dialog that wants it has said so.
      if (!files(e) || e.defaultPrevented) return
      e.preventDefault()
      e.dataTransfer!.dropEffect = may ? 'copy' : 'none'
    }
    const leave = (e: DragEvent) => {
      if (files(e) && --depth.current <= 0) {
        depth.current = 0
        setOver(false)
      }
    }
    const take = (e: DragEvent) => {
      depth.current = 0
      setOver(false)
      if (!files(e) || e.defaultPrevented) return
      e.preventDefault() // or the browser opens the file in place of the dashboard
      const what = may && e.dataTransfer ? dropped(e.dataTransfer) : undefined
      if (!what) return
      if (!what.file || !/\.ya?ml$/i.test(what.file.name)) return open(what)
      // A Compose file alone has its own page, which shows it before anything is made.
      void what.file.text().then((text) => {
        sessionStorage.setItem(COMPOSE_HANDOFF, text)
        void navigate({ to: '/import/compose', search: { project: projectId } })
      })
    }
    const on = { dragenter: enter, dragover: move, dragleave: leave, drop: take }
    for (const [name, fn] of Object.entries(on)) window.addEventListener(name, fn as EventListener)
    return () => {
      for (const [name, fn] of Object.entries(on)) window.removeEventListener(name, fn as EventListener)
    }
  }, [navigate, projectId, may, open])

  return (
    <>
      {over && (
        <div className="pointer-events-none absolute inset-3 z-40 flex items-center justify-center rounded-panel bg-[color-mix(in_srgb,var(--accent)_7%,transparent)] shadow-[inset_0_0_0_2px_var(--accent)] animate-fade-in">
          <span className="flex max-w-[80%] items-center gap-3 rounded-card bg-surface px-5 py-3.5 text-lead font-semibold shadow-float">
            <FolderUp aria-hidden className="size-5 shrink-0" />
            <span className="min-w-0 truncate">{project ? `Drop it to add it to ${project.name}` : 'Drop it to put it online'}</span>
          </span>
        </div>
      )}
      <DropReview drop={drop} />
    </>
  )
}
