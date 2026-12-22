import { useNavigate } from '@tanstack/react-router'
import { FileCode2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { COMPOSE_HANDOFF } from '../compose/composeText'

/** What happens to a file dropped anywhere on the window: a Compose file opens its import. */
export function WindowDrop({ projectId }: { projectId?: string }) {
  const navigate = useNavigate()
  const [over, setOver] = useState(false)
  // Moving over a child leaves the parent: only the last leave counts.
  const depth = useRef(0)
  useEffect(() => {
    const files = (e: DragEvent) => Array.from(e.dataTransfer?.items ?? []).some((i) => i.kind === 'file')
    const enter = (e: DragEvent) => {
      if (!files(e)) return
      depth.current++
      setOver(true)
    }
    const move = (e: DragEvent) => files(e) && e.preventDefault()
    const leave = (e: DragEvent) => {
      if (files(e) && --depth.current <= 0) {
        depth.current = 0
        setOver(false)
      }
    }
    const drop = (e: DragEvent) => {
      depth.current = 0
      setOver(false)
      // A field or a dialog that took the file has said so.
      if (e.defaultPrevented) return
      const f = e.dataTransfer?.files[0]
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
    }
    const on = { dragenter: enter, dragover: move, dragleave: leave, drop }
    for (const [name, fn] of Object.entries(on)) window.addEventListener(name, fn as EventListener)
    return () => {
      for (const [name, fn] of Object.entries(on)) window.removeEventListener(name, fn as EventListener)
    }
  }, [navigate, projectId])
  if (!over) return null
  return (
    <div className="pointer-events-none absolute inset-3 z-40 flex items-center justify-center rounded-panel bg-[color-mix(in_srgb,var(--accent)_7%,transparent)] shadow-[inset_0_0_0_2px_var(--accent)] animate-fade-in">
      <span className="flex items-center gap-3 rounded-card bg-surface px-5 py-3.5 text-lead font-semibold shadow-float">
        <FileCode2 className="size-5" aria-hidden />
        Drop a Compose file
      </span>
    </div>
  )
}
