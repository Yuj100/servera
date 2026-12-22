import { useEffect, useRef } from 'react'
import type { Dropped } from '@/lib/dropped'
import { environmentAt, openingEnvironment, useProject } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { DropReview } from './DropReview'
import type { Place } from './plans'
import { useDrop } from './useDrop'

/** A folder that was dropped or chosen, on its way into the project that is open then, or into a new one. */
export function DropFolder({ given, projectId, environmentId: env }: { given: Dropped; projectId?: string; environmentId?: string }) {
  const { current } = useWorkspace()
  const environments = useProject(projectId ?? '').data?.environments
  // One that is gone takes nothing: it goes where the project opens, as Add does.
  const environmentId = environments ? (environmentAt(environments, env) ?? openingEnvironment(environments))?.id : env
  const place = useRef<Place>({})
  useEffect(() => {
    place.current = projectId ? { projectId, environmentId } : { workspaceId: current?.id }
  })
  const drop = useDrop()
  const { open } = drop
  // Once for each folder: whoever goes on to another project does not take it along.
  useEffect(() => open(given, place.current), [open, given])
  return <DropReview drop={drop} />
}
