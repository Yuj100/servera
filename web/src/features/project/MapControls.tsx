import { useReactFlow, useReactFlowStoreApi } from '@xyflow/react'
import { Maximize, Minus, Plus } from 'lucide-react'
import { useEffect, useLayoutEffect, type RefObject } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { fitting, glide } from './mapView'

/** Tells how near the map is, at first and whenever that changes. */
export function Distance({ onChange }: { onChange: (zoom: number) => void }) {
  const { viewportStore } = useReactFlowStoreApi()
  useLayoutEffect(() => {
    let last = 0
    const tell = () => {
      const zoom = viewportStore.getState().transform[2]
      if (zoom !== last) onChange((last = zoom))
    }
    tell()
    return viewportStore.subscribe(tell)
  }, [viewportStore, onChange])
  return null
}

/** Zooming by hand, for a mouse without a wheel; there while the pointer is over the map. */
export function Zoom() {
  const flow = useReactFlow()
  return (
    // As high as the pill of what waits for a deploy (changesPill.ts), and on its line.
    <div className="absolute bottom-6 left-6 z-10 flex rounded-full bg-material p-1.5 opacity-0 shadow-float backdrop-blur-xl backdrop-saturate-150 transition-opacity duration-surface group-hover/map:opacity-100 focus-within:opacity-100 max-md:hidden pointer-coarse:hidden">
      <IconButton label="Zoom Out" size="sm" onClick={() => void flow.zoomOut({ duration: glide(220) })}>
        <Minus className="size-4" />
      </IconButton>
      <IconButton label="Show Everything" size="sm" onClick={() => void flow.fitView({ ...fitting(), duration: glide(280) })}>
        <Maximize className="size-4" />
      </IconButton>
      <IconButton label="Zoom In" size="sm" onClick={() => void flow.zoomIn({ duration: glide(220) })}>
        <Plus className="size-4" />
      </IconButton>
    </div>
  )
}

/**
 * When the screen changes shape (a folding phone opened or closed, a tablet turned), the project
 * is fitted to it again, so it never sits half off the new screen (ADR 0049). Small changes, as an
 * address bar sliding away, leave the view where it is.
 */
export function RefitOnResize({ map }: { map: RefObject<HTMLElement | null> }) {
  const flow = useReactFlow()
  useEffect(() => {
    if (!map.current) return
    let fitted: { width: number; height: number } | null = null
    // The size settles over a few frames after a fold: the refit waits for the last of them.
    let timer: ReturnType<typeof setTimeout> | undefined
    const watch = new ResizeObserver(([e]) => {
      const { width, height } = e.contentRect
      if (!width || !height) return
      const last = fitted
      if (!last) return void (fitted = { width, height })
      const turned = width > height !== last.width > last.height
      const changed = Math.abs(width - last.width) / last.width > 0.2 || Math.abs(height - last.height) / last.height > 0.2
      if (!turned && !changed) return
      fitted = { width, height }
      clearTimeout(timer)
      timer = setTimeout(() => void flow.fitView({ ...fitting(), duration: glide(280) }), 150)
    })
    watch.observe(map.current)
    return () => {
      watch.disconnect()
      clearTimeout(timer)
    }
  }, [flow, map])
  return null
}
