import * as RD from '@radix-ui/react-dialog'
import { useEffect, useMemo, useRef, useState } from 'react'
import { overlayClass, sheetClass } from '@/components/ui/Dialog'
import { DialogOverlay } from '@/components/ui/DialogOverlay'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import { environmentAt, openingEnvironment, useProject } from '@/lib/queries'
import { Add, type AddHandle } from './Add'
import { forgetTrip, tripFrom } from './trip'
import type { Place } from './useCreate'

/** Add (⇧⌘K) in an open project: into the environment in view. */
export function AddDialog({ open, onOpenChange, projectId, environmentId: env }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; environmentId?: string }) {
  const add = useRef<AddHandle>(null)
  const project = useProject(projectId)
  const environments = project.data?.environments
  // One that is gone takes nothing: it goes where the project opens.
  const environmentId = environments ? (environmentAt(environments, env) ?? openingEnvironment(environments))?.id : env
  const place = useMemo<Place | undefined>(() => (environmentId ? { projectId, environmentId, env: env && environmentId } : undefined), [projectId, environmentId, env])
  const [trip, setTrip] = useState(() => tripFrom(projectId, 'dialog'))
  // It is in place before it is opened: what is told on opening is kept until then.
  useEffect(() => {
    if (open) forgetTrip()
  }, [open])
  /** What had the focus when Add was called. */
  const before = useRef<Element | null>(null)
  const change = (o: boolean) => {
    if (!o) setTrip(undefined)
    onOpenChange(o)
  }
  return (
    <RD.Root open={open && !!place} onOpenChange={change}>
      <RD.Portal>
        <DialogOverlay className={overlayClass} />
        <RD.Content
          aria-describedby={undefined}
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            before.current = document.activeElement
            if (!add.current?.focus()) (e.currentTarget as HTMLElement).focus()
          }}
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            // The page of what was made has it already.
            if (document.activeElement === document.body && before.current instanceof HTMLElement) giveFocusBack(before.current)
          }}
          // One step back first; the dialog closes from its first step.
          onEscapeKeyDown={(e) => add.current?.back() && e.preventDefault()}
          className={cn('fixed top-3 left-1/2 z-50 w-[calc(100vw-1.5rem)] max-w-[640px] -translate-x-1/2 [--room:calc(100dvh-6.5rem)] sm:top-[14vh] sm:w-[calc(100vw-2rem)] sm:[--room:calc(82vh-4rem)]', sheetClass)}
        >
          <RD.Title className="sr-only">Add</RD.Title>
          {place && (
            <Add
              ref={add}
              dialog
              autoFocus={false}
              place={place}
              trip={trip}
              onDone={() => change(false)}
              closed={!open}
            />
          )}
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}
