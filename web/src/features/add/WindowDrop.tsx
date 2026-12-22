import { useNavigate } from '@tanstack/react-router'
import { FolderUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { dropped, type Dropped } from '@/lib/dropped'
import { useProject } from '@/lib/queries'
import { COMPOSE_HANDOFF } from '../compose/composeText'
import { useMayAdd } from './useMayAdd'

/**
 * A folder dropped anywhere goes online: into the project that is open, or into a new one. While it is
 * held over the window, one line says so. Whoever may not add anything is not offered it.
 */
export function WindowDrop({ projectId, onDrop }: { projectId?: string; onDrop: (what: Dropped) => void }) {
  const navigate = useNavigate()
  const may = useMayAdd(projectId)
  const name = useProject(projectId ?? '').data?.project.name
  const [over, setOver] = useState(false)
  // Moving over a child leaves the parent: only the last leave counts.
  const depth = useRef(0)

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
      if (!what.file || !/\.ya?ml$/i.test(what.file.name)) return onDrop(what)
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
  }, [navigate, projectId, may, onDrop])

  if (!over) return null
  return (
    <div className="pointer-events-none absolute inset-3 z-40 flex items-center justify-center rounded-panel bg-[color-mix(in_srgb,var(--accent)_7%,transparent)] shadow-[inset_0_0_0_2px_var(--accent)] animate-fade-in">
      <span className="flex max-w-[80%] items-center gap-3 rounded-card bg-surface px-5 py-3.5 text-lead font-semibold shadow-float">
        <FolderUp className="size-5 shrink-0" aria-hidden />
        <span className="min-w-0 truncate">{projectId && name ? `Drop it to add it to ${name}` : 'Drop it to put it online'}</span>
      </span>
    </div>
  )
}
