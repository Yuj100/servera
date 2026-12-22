import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { RenameIcon } from '@/components/ui/acts'
import { useState } from 'react'
import { ActionRow, Group, Groups, Row, ShowMore } from '@/components/Pane'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Switch } from '@/components/ui/Input'
import { MenuItem } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import { useFresh } from '@/lib/motion'
import { githubQuery, keys, openingEnvironment } from '@/lib/queries'
import type { Environment, Project } from '@/lib/types'
import { useIsProjectAdmin } from '@/lib/workspace'
import { NewEnvironmentDialog } from '../EnvironmentSwitcher'
import { DeleteEnvironmentDialog, RenameEnvironmentDialog } from './EnvironmentDialogs'
import { tellsGitHub } from './previews'
import { PreviewsGroup } from './PreviewsGroup'
import { usePreviews } from './usePreviews'

const FIRST = 8

/** The project's environments, the previews of its pull requests, and what GitHub is shown of a build. */
export function EnvironmentsSection({ project, environments, viewed }: { project: Project; environments: Environment[]; viewed?: string }) {
  const admin = useIsProjectAdmin(project.id)
  const previews = usePreviews(project.id)
  const github = useQuery({ ...githubQuery, staleTime: 30_000 })
  const [all, setAll] = useState(false)
  const [fresh, markFresh] = useFresh(2400)
  const creating = useDialog()
  const renaming = useDialog<Environment>()
  const deleting = useDialog<Environment>()

  const own = environments.filter((e) => !e.preview)
  // A preview is listed with its pull request. One without stands with the others, so that it can be deleted.
  const listed = previews.data?.previews.map((p) => p.environmentId)
  const lost = listed || previews.isError ? environments.filter((e) => e.preview && !listed?.includes(e.id)) : []
  const rows = [...own, ...lost]
  const shown = all || rows.length <= FIRST + 1 ? rows : rows.slice(0, FIRST)
  // A project keeps one, and previews are copies of one.
  const last = (e: Environment) => !e.preview && own.length === 1
  const builds = previews.data && github.data && tellsGitHub(previews.data, github.data)
  return (
    <Groups>
      <Group>
        {shown.map((e) => (
          <div key={e.id} style={{ viewTransitionName: `env-${e.id}` }} className={cn(fresh === e.id && 'animate-row-fresh')}>
            <Row
              title={e.name}
              value={e.preview && <span className="block max-w-40 truncate sm:max-w-80">{e.preview.title}</span>}
              to={{ to: '/projects/$projectId', params: { projectId: project.id }, search: { env: e.id } }}
              menuLabel={`More for ${e.name}`}
              menu={
                admin &&
                !last(e) && (
                  <>
                    <MenuItem icon={<RenameIcon />} onSelect={() => renaming.show(e)}>
                      Rename…
                    </MenuItem>
                    <MenuItem danger icon={<Trash2 />} onSelect={() => deleting.show(e)}>
                      Delete…
                    </MenuItem>
                  </>
                )
              }
            >
              {admin && last(e) && (
                <IconButton label="Rename" size="sm" className="-mr-2" onClick={() => renaming.show(e)}>
                  <RenameIcon className="size-4" />
                </IconButton>
              )}
            </Row>
          </div>
        ))}
        <ShowMore left={rows.length - shown.length} onPress={() => setAll(true)} />
        {admin && (
          <ActionRow icon={<Plus />} onPress={creating.show}>
            New Environment
          </ActionRow>
        )}
      </Group>

      <PreviewsGroup projectId={project.id} bases={own} previews={previews} github={github} onDelete={(id) => deleting.show(environments.find((e) => e.id === id)!)}>
        {(builds || project.githubBuildLogs) && <BuildLogs project={project} admin={admin} />}
      </PreviewsGroup>

      <NewEnvironmentDialog
        open={creating.open}
        onOpenChange={(o) => !o && creating.close()}
        projectId={project.id}
        environments={own}
        defaultFrom={own.find((e) => e.id === viewed)?.id ?? openingEnvironment(own)?.id ?? ''}
        onCreated={(id) => {
          setAll(true)
          markFresh(id)
        }}
      />
      {renaming.item && <RenameEnvironmentDialog key={`rename-${renaming.key}`} environment={renaming.item} open={renaming.open} onClose={renaming.close} onRenamed={markFresh} />}
      {deleting.item && <DeleteEnvironmentDialog key={`delete-${deleting.key}`} environment={deleting.item} open={deleting.open} onClose={deleting.close} />}
    </Groups>
  )
}

/**
 * A failed build's last lines in its GitHub check (ADR 0064): off unless chosen, since everyone who
 * reads the repository reads the check. Public repositories never get them.
 */
function BuildLogs({ project, admin }: { project: Project; admin: boolean }) {
  const qc = useQueryClient()
  const asking = useDialog()
  const set = useMutation({
    mutationFn: async (on: boolean) => {
      await api.updateProject(project.id, { githubBuildLogs: on })
      await qc.invalidateQueries({ queryKey: keys.project(project.id) })
    },
    // Said in the dialog that asked, or under the row.
    meta: { silent: true },
    onSuccess: asking.close,
  })
  const on = set.isPending && !set.variables ? false : project.githubBuildLogs
  const title = 'Build logs on GitHub'
  return (
    <>
      {admin ? (
        <Row title={title} note={!asking.open && set.error && errorMessage(set.error)} tone="danger">
          <Switch
            label={title}
            checked={on}
            onChange={(next) => {
              set.reset()
              if (next) asking.show()
              else set.mutate(false)
            }}
          />
        </Row>
      ) : (
        <Row title={title} value={on ? 'On' : 'Off'} />
      )}
      <ConfirmDialog
        open={asking.open}
        onOpenChange={(o) => {
          if (o) return
          asking.close()
          set.reset()
        }}
        title="Show Build Logs on GitHub?"
        description="The last 50 lines of a failed build are shown with its commit, to everyone who can read the repository. Those of a public repository stay here."
        confirmLabel="Show"
        loading={set.isPending}
        onConfirm={() => set.mutate(true)}
      >
        {set.error && <ErrorState message={errorMessage(set.error)} />}
      </ConfirmDialog>
    </>
  )
}
