import { Link } from '@tanstack/react-router'
import { KeyRound, Layers, Settings2, SlidersHorizontal, Webhook } from 'lucide-react'
import type { ReactNode } from 'react'
import { projectSettingsRoute } from '@/app/router'
import { InfoTip } from '@/components/ui/InfoTip'
import { PageError } from '@/components/ui/EmptyState'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { PROJECT_PANES, type ProjectPane } from '@/lib/places'
import { openingEnvironment, useProject } from '@/lib/queries'
import { DangerSection } from './DangerSection'
import { EnvironmentsSection } from './EnvironmentsSection'
import { GeneralSection } from './GeneralSection'
import { PreviewsSection } from './PreviewsSection'
import { SharedVariablesSection } from './SharedVariablesSection'
import { TokensSection } from './TokensSection'
import { WebhooksSection } from './WebhooksSection'

const PANES: Record<ProjectPane, { title: string; icon: ReactNode }> = {
  general: { title: 'General', icon: <Settings2 /> },
  variables: { title: 'Variables', icon: <SlidersHorizontal /> },
  environments: { title: 'Environments', icon: <Layers /> },
  access: { title: 'Access', icon: <KeyRound /> },
  webhooks: { title: 'Webhooks', icon: <Webhook /> },
}

/** A pane's title, with an (i) for what it would otherwise explain in text, and its action. */
export function SectionHeader({ title, info, action }: { title: string; info?: ReactNode; action?: ReactNode }) {
  return (
    <header className="mb-6 flex min-h-9 items-center gap-2 sm:mb-8">
      <h1 className="text-heading leading-tight font-semibold tracking-[-0.015em]">{title}</h1>
      {info && <InfoTip>{info}</InfoTip>}
      {action && <div className="ml-auto">{action}</div>}
    </header>
  )
}

/** A project's settings (experience.md, "Settings"): the form of the home's, with five panes. */
export function SettingsPage() {
  const { projectId, pane } = projectSettingsRoute.useParams() as { projectId: string; pane: ProjectPane }
  const search = projectSettingsRoute.useSearch()
  const project = useProject(projectId)
  const environments = project.data?.environments ?? []
  const env = environments.find((e) => e.id === search.env) ?? openingEnvironment(environments)

  let body: ReactNode = <SkeletonRows rows={4} />
  if (project.isError) body = <PageError message={errorMessage(project.error)} onRetry={() => void project.refetch()} />
  else if (project.data && env) {
    const p = project.data.project
    body = {
      general: (
        <div className="flex flex-col gap-10">
          <GeneralSection project={p} />
          <DangerSection project={p} environmentId={env.id} />
        </div>
      ),
      variables: <SharedVariablesSection projectId={p.id} environments={environments} initial={env} />,
      environments: (
        <div className="flex flex-col gap-10">
          <EnvironmentsSection projectId={p.id} environments={environments} current={env} />
          <PreviewsSection projectId={p.id} environments={environments} />
        </div>
      ),
      access: <TokensSection projectId={p.id} />,
      webhooks: <WebhooksSection projectId={p.id} environments={environments} />,
    }[pane]
  }

  return (
    // Below a tablet's width the panes are one row that scrolls sideways, above the pane (ADR 0049).
    <div className="flex h-full flex-col md:flex-row">
      <nav
        aria-label="Project settings"
        className="flex shrink-0 gap-1.5 overflow-x-auto border-b border-border px-3 py-2 [scrollbar-width:none] md:w-56 md:flex-col md:gap-0.5 md:overflow-visible md:border-r md:border-b-0 md:p-3 md:pt-6"
      >
        {PROJECT_PANES.map((p) => (
          <Link
            key={p}
            to="/projects/$projectId/settings/$pane"
            params={{ projectId, pane: p }}
            search={{ env: search.env }}
            aria-current={pane === p ? 'page' : undefined}
            className={cn(
              'flex h-9 shrink-0 items-center gap-2 rounded-full px-3.5 text-body whitespace-nowrap transition-colors md:gap-2.5 md:rounded-control md:px-2.5 md:text-lead [&>svg]:size-4 [&>svg]:stroke-[1.75] md:[&>svg]:size-[18px]',
              pane === p
                ? 'bg-fg font-medium text-bg md:bg-surface-3 md:text-fg'
                : 'bg-surface-2 text-fg-muted hover:text-fg md:bg-transparent md:hover:bg-surface-2',
            )}
          >
            {PANES[p].icon}
            {PANES[p].title}
          </Link>
        ))}
      </nav>
      {/* The gutter is kept on every pane, so a long one does not narrow the page by a scrollbar's
          width and move it sideways. */}
      <div className="h-full min-w-0 flex-1 overflow-y-auto scrollbar-gutter-stable">
        <div key={pane} className="mx-auto max-w-[820px] px-4 pt-6 pb-20 animate-appear sm:px-8 sm:pt-10 lg:px-12">
          {body}
        </div>
      </div>
    </div>
  )
}
