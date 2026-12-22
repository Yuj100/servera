import { useSearch } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { Add } from './Add'
import { forgetTrip, tripFrom } from './trip'
import { useMayAdd } from './useMayAdd'

/** What stands on the map of a project with nothing in it: Add itself. */
export function EmptyProject({ projectId, environmentId }: { projectId: string; environmentId: string }) {
  const { env } = useSearch({ strict: false })
  const place = useMemo(() => ({ projectId, environmentId, env }), [projectId, environmentId, env])
  const [trip] = useState(() => tripFrom(projectId, 'map'))
  useEffect(() => {
    if (trip) forgetTrip()
  }, [trip])
  if (!useMayAdd(projectId)) return <p className="pointer-events-none absolute inset-0 flex items-center justify-center text-lead text-fg-muted">Nothing here yet</p>
  return (
    <div className="pointer-events-none absolute inset-0 flex justify-center px-3 pt-[max(4.5rem,calc((100dvh-604px)/2))] sm:px-8">
      <Add key={environmentId} place={place} trip={trip} className="over pointer-events-auto h-fit w-full max-w-[640px] rounded-dialog bg-surface shadow-card animate-rise [--room:calc(100dvh-10rem)]" />
    </div>
  )
}
