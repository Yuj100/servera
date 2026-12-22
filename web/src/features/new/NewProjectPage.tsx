import { useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { Page } from '@/components/Page'
import { Add } from '@/features/add/Add'
import { endTrip } from '@/features/add/trip'
import { useWayBack } from '@/lib/wayBack'

/** Add at home (experience.md, "Add"): each choice starts a project of its own. */
export function NewProjectPage() {
  const navigate = useNavigate()
  const { github } = useSearch({ strict: false })
  const [trip] = useState(github)
  useEffect(() => {
    if (!github) return
    const projectId = endTrip(github)
    if (projectId) void navigate({ to: '/projects/$projectId', params: { projectId }, search: {}, replace: true })
    else void navigate({ to: '/new', search: {}, replace: true })
  }, [github, navigate])
  useWayBack(() => void navigate({ to: '/' }))
  return (
    <div className="h-full">
      <Page width="wide">
        <h1 className="sr-only">New Project</h1>
        <Add page trip={trip} onLeave={() => void navigate({ to: '/' })} className="pane mx-auto rounded-dialog mt-[4vh] max-w-[640px] [--room:calc(100dvh-14rem)]" />
      </Page>
    </div>
  )
}
