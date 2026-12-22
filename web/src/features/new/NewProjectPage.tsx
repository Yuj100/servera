import { useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { Page } from '@/components/Page'
import { atEdge, BackArrow } from '@/components/ui/BackArrow'
import { Add } from '@/features/add/Add'
import { endTrip } from '@/features/add/trip'
import { cn } from '@/lib/cn'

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
  return (
    <div className="group relative h-full">
      {/* A step in, the arrow of the step is the one that leads back; it comes later, so a phone's bar takes that one too. */}
      <BackArrow to={{ to: '/' }} className={cn(atEdge, 'group-has-[label_.own-arrow]:hidden')} />
      <Page width="wide">
        <h1 className="sr-only">New Project</h1>
        <Add page trip={trip} onLeave={() => void navigate({ to: '/' })} className="pane mx-auto rounded-dialog mt-[4vh] max-w-[640px] [--room:calc(100dvh-14rem)]" />
      </Page>
    </div>
  )
}
