import { useLocation, type LinkProps } from '@tanstack/react-router'
import { useEffect, useRef, type ReactNode } from 'react'
import { projectSettingsRoute } from '@/app/router'
import { NotYours } from '@/components/NotYours'
import { SettingsFrame } from '@/components/Pane'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { PROJECT_PANE_NAMES, PROJECT_PANES, type ProjectGroup, type ProjectPane } from '@/lib/places'
import { environmentAt, useProject } from '@/lib/queries'
import { useFailure } from '@/lib/useFailure'
import { useCanDeploy } from '@/lib/workspace'
import { useInstead } from '../useInstead'
import { AccessSection } from './AccessSection'
import { EnvironmentsSection } from './EnvironmentsSection'
import { GeneralSection } from './GeneralSection'
import { SharedVariablesSection } from './SharedVariablesSection'
import { WebhooksSection } from './WebhooksSection'

/** A project's settings (experience.md, "Settings"): the form of Servera's own. Only the variables have a pane to themselves. */
export function SettingsPage() {
  const { projectId, pane } = projectSettingsRoute.useParams() as { projectId: string; pane: ProjectPane }
  const search = projectSettingsRoute.useSearch()
  // Variables hold secrets: whoever only looks does not see them, and has no pane for them.
  const deploys = useCanDeploy(projectId)
  const items = PROJECT_PANES.filter((p) => p !== 'variables' || deploys).map((p) => ({
    id: p,
    label: PROJECT_PANE_NAMES[p],
    to: { to: '/projects/$projectId/settings/$pane', params: { projectId, pane: p }, search: { env: search.env } } as LinkProps,
    current: p === pane,
  }))
  // Only the shared variables are an environment's.
  const instead = useInstead(projectId, pane === 'variables' ? search.env : undefined)
  if (instead) return instead
  return (
    <SettingsFrame label="Project settings" items={items} pane={pane}>
      {/* The old Variables pane brings its own. */}
      {pane !== 'variables' && <h1 className="sr-only">{PROJECT_PANE_NAMES[pane]}</h1>}
      {pane === 'variables' && !deploys ? (
        <NotYours who="viewers" />
      ) : (
        <PaneBody projectId={projectId} pane={pane} env={search.env} />
      )}
    </SettingsFrame>
  )
}

function PaneBody({ projectId, pane, env }: { projectId: string; pane: ProjectPane; env?: string }) {
  const { data, error, refetch } = useProject(projectId)
  const failure = useFailure({ data, error })
  if (failure) return <PageError error={failure} onRetry={() => refetch()} />
  if (!data) return <SkeletonRows rows={3} />
  const { project, environments } = data
  if (pane === 'variables') {
    const shown = environmentAt(environments, env)
    return shown && <SharedVariablesSection projectId={projectId} environments={environments} initial={shown} />
  }
  return (
    <GeneralSection project={project}>
      <Place id="environments">
        <EnvironmentsSection project={project} environments={environments} viewed={env} />
      </Place>
      <Place id="tokens">
        <AccessSection projectId={projectId} />
      </Place>
      <Place id="webhooks">
        <WebhooksSection projectId={projectId} environments={environments} />
      </Place>
    </GeneralSection>
  )
}

/** A group that an address can lead to. It stays in view while those above it get their rows, until somebody scrolls. */
function Place({ id, children }: { id: ProjectGroup; children: ReactNode }) {
  const place = useRef<HTMLDivElement>(null)
  const meant = useLocation({ select: (l) => l.hash === id })
  useEffect(() => {
    const el = place.current
    if (!meant || !el?.parentElement) return
    const show = () => el.scrollIntoView({ block: 'start' })
    const grown = new ResizeObserver(show)
    grown.observe(el.parentElement)
    const stop = () => grown.disconnect()
    const signs = ['wheel', 'touchmove', 'pointerdown', 'keydown'] as const
    for (const s of signs) window.addEventListener(s, stop, { once: true, passive: true })
    return () => {
      stop()
      for (const s of signs) window.removeEventListener(s, stop)
    }
  }, [meant])
  return (
    <div ref={place} className="scroll-mt-6">
      {children}
    </div>
  )
}
