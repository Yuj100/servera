import type { LinkProps } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { projectSettingsRoute } from '@/app/router'
import { SettingsFrame } from '@/components/Pane'
import { EmptyState, PageError } from '@/components/ui/EmptyState'
import { InfoTip } from '@/components/ui/InfoTip'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { PROJECT_PANES, type ProjectPane } from '@/lib/places'
import { openingEnvironment, useProject } from '@/lib/queries'
import { useCanDeploy } from '@/lib/workspace'
import { AccessSection } from './AccessSection'
import { EnvironmentsSection } from './EnvironmentsSection'
import { GeneralSection } from './GeneralSection'
import { SharedVariablesSection } from './SharedVariablesSection'
import { WebhooksSection } from './WebhooksSection'

const TITLES: Record<ProjectPane, string> = {
  general: 'General',
  variables: 'Variables',
  environments: 'Environments',
  access: 'Access',
  webhooks: 'Webhooks',
}

/** Only the Variables pane still has one; it goes with that pane's next version. */
export function SectionHeader({ title, info, action }: { title: string; info?: ReactNode; action?: ReactNode }) {
  return (
    <header className="mb-6 flex min-h-9 items-center gap-2 sm:mb-8">
      <h1 className="text-heading leading-tight font-semibold tracking-[-0.015em]">{title}</h1>
      {info && <InfoTip>{info}</InfoTip>}
      {action && <div className="ml-auto">{action}</div>}
    </header>
  )
}

/** A project's settings (experience.md, "Settings"): the form of Servera's own, with five panes. */
export function SettingsPage() {
  const { projectId, pane } = projectSettingsRoute.useParams() as { projectId: string; pane: ProjectPane }
  const search = projectSettingsRoute.useSearch()
  // Variables hold secrets: whoever only looks does not see them, and has no pane for them.
  const deploys = useCanDeploy(projectId)
  const items = PROJECT_PANES.filter((p) => p !== 'variables' || deploys).map((p) => ({
    id: p,
    label: TITLES[p],
    to: { to: '/projects/$projectId/settings/$pane', params: { projectId, pane: p }, search: { env: search.env } } as LinkProps,
    current: p === pane,
  }))
  return (
    <SettingsFrame label="Project settings" items={items} pane={pane}>
      {/* The old Variables pane brings its own. */}
      {pane !== 'variables' && <h1 className="sr-only">{TITLES[pane]}</h1>}
      {pane === 'variables' && !deploys ? (
        <EmptyState title="Variables are for people who deploy" description="Ask an admin of this workspace to let you." />
      ) : (
        <PaneBody projectId={projectId} pane={pane} env={search.env} />
      )}
    </SettingsFrame>
  )
}

function PaneBody({ projectId, pane, env }: { projectId: string; pane: ProjectPane; env?: string }) {
  const { data, error, refetch } = useProject(projectId)
  if (error && !data) return <PageError message={errorMessage(error)} onRetry={() => void refetch()} />
  if (!data) return <SkeletonRows rows={3} />
  const { project, environments } = data
  switch (pane) {
    case 'general':
      return <GeneralSection project={project} />
    case 'variables': {
      const shown = environments.find((e) => e.id === env) ?? openingEnvironment(environments)
      return shown && <SharedVariablesSection projectId={projectId} environments={environments} initial={shown} />
    }
    case 'environments':
      return <EnvironmentsSection project={project} environments={environments} viewed={env} />
    case 'access':
      return <AccessSection projectId={projectId} />
    case 'webhooks':
      return <WebhooksSection projectId={projectId} environments={environments} />
  }
}
