import type { UseQueryResult } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ChevronDown, ExternalLink, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useWindowActions } from '@/app/windowActions'
import { ActionRow, EmptyRow, Group, Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Done } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { Switch } from '@/components/ui/Input'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { MenuFacts } from '@/features/settings/MenuFacts'
import { errorMessage } from '@/lib/api'
import { useDialog } from '@/lib/dialog'
import { shortSha } from '@/lib/format'
import { repoLabel } from '@/lib/github'
import { useFlash } from '@/lib/motion'
import { useIsAdmin } from '@/lib/queries'
import type { Environment, GitHubStatus, ProjectPreviews, PullRequestPreview, UUID } from '@/lib/types'
import { useCanDeploy, useIsProjectAdmin } from '@/lib/workspace'
import { PreviewSettingsDialog } from './PreviewSettingsDialog'
import { askLine, everyMinutes, factsOf, inOrder, list, missingFor, missingLine, seedProblem, stateWord, viewLabel, withoutApp, type Missing } from './previews'
import { useApprovePreview, useSetPreviews, useSyncPreviews } from './usePreviews'

const FIRST = 8
const TITLE = 'Pull request previews'

/**
 * An environment for each open pull request (ADR 0041), on GitHub, GitLab, Gitea and Forgejo (ADR
 * 0045): the switch, what they are copies of, and the pull requests there are.
 */
export function PreviewsGroup({
  projectId,
  bases,
  previews,
  github,
  onDelete,
}: {
  projectId: UUID
  /** The environments one can be a copy of. */
  bases: Environment[]
  previews: UseQueryResult<ProjectPreviews>
  github: UseQueryResult<GitHubStatus>
  onDelete: (environmentId: UUID) => void
}) {
  const admin = useIsProjectAdmin(projectId)
  const deploys = useCanDeploy(projectId)
  const installs = useIsAdmin()
  const set = useSetPreviews(projectId)
  const sync = useSyncPreviews(projectId)
  const [checked, flashChecked] = useFlash(2400)
  const turningOff = useDialog()
  const changing = useDialog()

  const { data: d, error, refetch } = previews
  if (error && !d)
    return (
      <Group>
        <Row title={TITLE} note={errorMessage(error)} tone="danger">
          <Button size="sm" onClick={() => void refetch()}>
            Try Again
          </Button>
        </Row>
      </Group>
    )
  // The row stands from the start; what it can do comes with the answers.
  if (!d || github.isPending)
    return (
      <Group>
        <Row title={TITLE} />
      </Group>
    )

  const missing = missingFor(d, github.data)
  // What was chosen shows at once; turning on looks at every pull request, which takes a moment.
  const on = set.isPending ? set.variables.enabled : d.settings.enabled
  const live = d.previews.filter((p) => p.environmentId).length
  const gone = d.databases.filter((db) => db.seed?.missing).map((db) => db.name)
  const withData = d.databases.some((db) => db.seed && !db.seed.missing)
  const minutes = everyMinutes(d)
  return (
    <Group>
      <Row
        title={TITLE}
        note={missing && (admin || on) && `${missingLine(missing)}${missing.what === 'source' && !installs ? '. An administrator of this Servera can change that.' : ''}`}
        tone={on ? 'warning' : undefined}
        value={sync.isPending ? 'Checking…' : checked && on ? <Done>Checked</Done> : !admin ? (on ? 'On' : 'Off') : undefined}
        menuLabel="More for previews"
        menu={
          on &&
          !missing &&
          deploys && (
            <MenuItem icon={<RefreshCw />} hint={minutes === 1 ? 'By itself, every minute' : 'By itself, every five minutes'} onSelect={() => sync.mutate(undefined, { onSuccess: flashChecked })}>
              Check Now
            </MenuItem>
          )
        }
      >
        {admin && (
          <>
            {missing && <Connect projectId={projectId} missing={missing} environmentId={d.base?.id} installs={installs} />}
            {(!missing || on) && (
              <Switch
                label={TITLE}
                checked={on}
                disabled={set.isPending}
                onChange={(next) => (!next && live > 0 ? turningOff.show() : set.mutate({ ...d.settings, enabled: next }))}
              />
            )}
          </>
        )}
      </Row>
      {on && !missing && (
        <>
          <Row
            title="Each preview"
            note={gone.length > 0 && `The backup chosen for ${list(gone)} is gone: ${gone.length > 1 ? 'they start' : 'it starts'} empty`}
            tone="warning"
            value={
              <span className="block max-w-44 truncate sm:max-w-80">
                <span className="max-sm:hidden">Copy of </span>
                {d.base?.name ?? 'production'}
                {withData && ', with data'}
              </span>
            }
            onPress={admin ? changing.show : undefined}
          />
          {d.unread.map((repo) => (
            <Row key={repo} title={repoLabel(repo)} note="Servera cannot read its pull requests" tone="warning">
              {installs && <Connect projectId={projectId} missing={{ what: 'source', repos: [repo] }} installs />}
            </Row>
          ))}
          {withoutApp(d.repos, github.data).map((account) => (
            <Row key={account} title={account} note="The GitHub app is not installed there" tone="warning">
              {installs && github.data?.installUrl && (
                <Button size="sm" onClick={() => window.open(github.data.installUrl, '_blank', 'noopener,noreferrer')}>
                  Install…
                </Button>
              )}
            </Row>
          ))}
          <PullRequests projectId={projectId} d={d} admin={admin} busy={set.isPending} onDelete={onDelete} />
        </>
      )}
      <ConfirmDialog
        open={turningOff.open}
        onOpenChange={(o) => !o && turningOff.close()}
        title="Turn Off Previews?"
        description={`${live === 1 ? 'The open one is' : `The ${live} open ones are`} deleted with ${live === 1 ? 'its' : 'their'} data. Pull requests get new ones when previews are on again.`}
        confirmLabel="Turn Off"
        danger
        onConfirm={() => {
          turningOff.close()
          set.mutate({ ...d.settings, enabled: false })
        }}
      />
      <PreviewSettingsDialog key={changing.key} projectId={projectId} bases={bases} previews={d} open={changing.open} onClose={changing.close} />
    </Group>
  )
}

/** The way to what previews still need: an account that can read the repositories, or a service built from one. */
function Connect({ projectId, missing, environmentId, installs }: { projectId: UUID; missing: Missing; environmentId?: UUID; installs: boolean }) {
  const navigate = useNavigate()
  const { add } = useWindowActions()
  if (missing.what === 'source')
    return (
      installs && (
        <Button size="sm" onClick={() => void navigate({ to: '/settings/$pane', params: { pane: 'sources' } })}>
          Connect…
        </Button>
      )
    )
  const open = (service: UUID) =>
    void navigate({ to: '/projects/$projectId', params: { projectId }, search: { env: environmentId, service, tab: 'settings', section: 'source' } })
  const { services } = missing
  if (services.length === 0)
    return (
      <Button size="sm" onClick={add}>
        Add Service…
      </Button>
    )
  if (services.length === 1)
    return (
      <Button size="sm" onClick={() => open(services[0].id)}>
        Connect…
      </Button>
    )
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <Button size="sm">
          Connect
          <ChevronDown className="-mr-1 size-3.5 text-fg-muted" aria-hidden />
        </Button>
      </MenuTrigger>
      <MenuContent align="end">
        {services.map((s) => (
          <MenuItem key={s.id} onSelect={() => open(s.id)}>
            {s.name}
          </MenuItem>
        ))}
      </MenuContent>
    </MenuRoot>
  )
}

function PullRequests({ projectId, d, admin, busy, onDelete }: { projectId: UUID; d: ProjectPreviews; admin: boolean; busy: boolean; onDelete: (environmentId: UUID) => void }) {
  const [all, setAll] = useState(false)
  const approving = useDialog<PullRequestPreview>()
  const approve = useApprovePreview(projectId)
  const rows = inOrder(d.previews)
  if (rows.length === 0) return <EmptyRow>{busy ? 'Looking for pull requests…' : 'No open pull requests'}</EmptyRow>
  const shown = all || rows.length <= FIRST + 1 ? rows : rows.slice(0, FIRST)
  const p = approving.item
  return (
    <>
      {shown.map((p) => {
        const problem = seedProblem(p.seeds)
        const asks = askLine(p)
        return (
          <div key={p.id} style={{ viewTransitionName: `preview-${p.id}` }}>
            <Row
              title={
                <>
                  <span className="text-fg-muted tabular-nums">#{p.number}</span> {p.title}
                </>
              }
              note={asks || !problem ? [d.repos.length > 1 && repoLabel(p.repo), asks].filter(Boolean).join(' · ') : problem}
              tone={problem && !asks ? 'warning' : undefined}
              value={stateWord(p)}
              to={p.environmentId ? { to: '/projects/$projectId', params: { projectId }, search: { env: p.environmentId } } : undefined}
              menuLabel={`More for #${p.number}`}
              menu={
                <>
                  <MenuFacts>{factsOf(p)}</MenuFacts>
                  <MenuItem icon={<ExternalLink />} onSelect={() => window.open(p.url, '_blank', 'noopener,noreferrer')}>
                    {viewLabel(p.repo)}
                  </MenuItem>
                  {admin && p.environmentId && (
                    <MenuItem danger icon={<Trash2 />} onSelect={() => onDelete(p.environmentId!)}>
                      Delete Preview…
                    </MenuItem>
                  )}
                </>
              }
            >
              {asks && admin && (
                <Button
                  size="sm"
                  onClick={() => {
                    approve.reset()
                    approving.show(p)
                  }}
                >
                  Run…
                </Button>
              )}
            </Row>
          </div>
        )
      })}
      {shown.length < rows.length && (
        <ActionRow onPress={() => setAll(true)}>Show {rows.length - shown.length} More</ActionRow>
      )}
      <ConfirmDialog
        open={approving.open}
        onOpenChange={(o) => !o && approving.close()}
        title={p?.state === 'approval' ? `Run the New Commit of #${p.number}?` : `Run #${p?.number} From ${p?.author ? `${p.author}'s` : 'a'} Fork?`}
        description={`Commit ${shortSha(p?.headSha)} runs with a copy of the variables of ${d.base?.name}, except sealed ones. The next commit asks again.`}
        confirmLabel="Run"
        loading={approve.isPending}
        onConfirm={() => p && approve.mutate(p, { onSuccess: approving.close })}
      >
        {approve.error && <ErrorState message={errorMessage(approve.error)} />}
        {p && (
          <a href={p.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 self-start text-body font-medium hover:underline">
            Read the Changes
            <ExternalLink className="size-3.5 text-fg-muted" aria-hidden />
          </a>
        )}
      </ConfirmDialog>
    </>
  )
}
