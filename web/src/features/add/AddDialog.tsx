import * as RD from '@radix-ui/react-dialog'
import { useEffect, useMemo, useRef, useState } from 'react'
import { overlayClass, sheetClass } from '@/components/ui/Dialog'
import { cn } from '@/lib/cn'
import { openingEnvironment, useProject } from '@/lib/queries'
import { Add, type AddHandle } from './Add'
import { forgetTrip, tripFrom } from './trip'
import type { Place } from './useCreate'

/** Add (⇧⌘K) in an open project: into the environment in view. */
export function AddDialog({ open, onOpenChange, projectId, environmentId: env }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; environmentId?: string }) {
  const add = useRef<AddHandle>(null)
  const project = useProject(projectId)
  const environmentId = env ?? openingEnvironment(project.data?.environments ?? [])?.id
  const place = useMemo<Place | undefined>(() => (environmentId ? { projectId, environmentId, env } : undefined), [projectId, environmentId, env])
  const [trip, setTrip] = useState(() => tripFrom(projectId, 'dialog'))
  // It is in place before it is opened: what is told on opening is kept until then.
  useEffect(() => {
    if (open) forgetTrip()
  }, [open])
  /** What had the focus when Add was called, and whether that was to be seen. */
  const before = useRef<{ el: HTMLElement; ring: boolean }>(undefined)
  const change = (o: boolean) => {
    if (!o) setTrip(undefined)
    onOpenChange(o)
  }
  return (
    <RD.Root open={open && !!place} onOpenChange={change}>
      <RD.Portal>
        <RD.Overlay className={overlayClass} />
        <RD.Content
          aria-describedby={undefined}
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            const el = document.activeElement
            before.current = el instanceof HTMLElement ? { el, ring: el.matches(':focus-visible') } : undefined
            if (!add.current?.focus()) (e.currentTarget as HTMLElement).focus()
          }}
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            if (document.activeElement === document.body) before.current?.el.focus({ preventScroll: true, focusVisible: before.current.ring })
          }}
          // One step back first; the dialog closes from its first step.
          onEscapeKeyDown={(e) => add.current?.back() && e.preventDefault()}
          className={cn('fixed top-3 left-1/2 z-50 w-[calc(100vw-1.5rem)] max-w-[640px] -translate-x-1/2 [--room:calc(100dvh-6.5rem)] sm:top-[14vh] sm:w-[calc(100vw-2rem)] sm:[--room:calc(82vh-4rem)]', sheetClass)}
        >
          <RD.Title className="sr-only">Add</RD.Title>
          {place && (
            <Add
              ref={add}
              autoFocus={false}
              place={place}
              trip={trip}
              onDone={() => {
                // It opens what it made, and the focus is there.
                before.current = undefined
                change(false)
              }}
            />
          )}
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}
