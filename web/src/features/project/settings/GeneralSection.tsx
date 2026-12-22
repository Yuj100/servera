import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { LogoPicker } from '@/components/LogoPicker'
import { ActionRow, Group, Groups, Row } from '@/components/Pane'
import { ProjectLogo } from '@/components/ProjectLogo'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Input } from '@/components/ui/Input'
import { Spinner } from '@/components/ui/Spinner'
import { RecentlyDeletedDialog } from '@/features/deleted/RecentlyDeleted'
import { api, errorMessage } from '@/lib/api'
import { useDeleted } from '@/lib/deleted'
import { useDialog } from '@/lib/dialog'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Project } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { DeleteProjectDialog } from './DeleteProjectDialog'
import { MoveProjectDialog } from './MoveProjectDialog'

/** What a project is called and looks like, where it is, and its end. */
export function GeneralSection({ project }: { project: Project }) {
  const qc = useQueryClient()
  const { workspaces } = useWorkspace()
  const here = workspaces.find((w) => w.id === project.workspaceId)
  const admin = here?.role === 'owner' || here?.role === 'admin'
  // Only the workspaces its admin may put it into.
  const elsewhere = admin ? workspaces.filter((w) => w !== here && (w.role === 'owner' || w.role === 'admin')) : []
  const deleted = useDeleted()
  const gone = deleted.data?.items.filter((d) => d.projectId === project.id).length ?? 0
  const moving = useDialog()
  const deleting = useDialog()
  const recent = useDialog()
  const refresh = () => Promise.all([qc.invalidateQueries({ queryKey: keys.project(project.id) }), qc.invalidateQueries({ queryKey: keys.projects })])
  return (
    <Groups>
      <Group>
        {admin ? <NameRow project={project} refresh={refresh} /> : <Row title="Name" value={project.name} />}
        {admin ? (
          <LogoPicker
            logo={project.logo}
            label={project.name}
            upload={(png) => api.setProjectLogo(project.id, png).then(refresh)}
            remove={() => api.deleteProjectLogo(project.id).then(refresh)}
          />
        ) : (
          project.logo && (
            <Row title="Picture">
              <ProjectLogo logo={project.logo} size="lg" />
            </Row>
          )
        )}
        {elsewhere.length > 0 && <Row title="Workspace" value={here?.name} onPress={moving.show} />}
      </Group>
      {/* Whole or not at all: nothing in it moves when the count arrives. */}
      {!deleted.isPending && (here?.role === 'owner' || gone > 0 || recent.open) && (
        <Group>
          {(gone > 0 || recent.open) && <Row title="Recently Deleted" value={gone} onPress={recent.show} />}
          {here?.role === 'owner' && (
            <ActionRow danger onPress={deleting.show}>
              Delete Project…
            </ActionRow>
          )}
        </Group>
      )}
      <MoveProjectDialog key={`move-${moving.key}`} project={project} from={here?.name} to={elsewhere} open={moving.open} onClose={moving.close} />
      <DeleteProjectDialog key={`delete-${deleting.key}`} project={project} open={deleting.open} onClose={deleting.close} />
      <RecentlyDeletedDialog project={project.id} open={recent.open} onOpenChange={(o) => !o && recent.close()} />
    </Groups>
  )
}

/**
 * The name saves when the field is left or Enter is pressed, and says so with a check; Escape puts
 * back what it was. What cannot be saved stays in the field with the reason.
 */
function NameRow({ project, refresh }: { project: Project; refresh: () => Promise<unknown> }) {
  const id = useId()
  const [draft, setDraft] = useState<string | null>(null)
  const [empty, setEmpty] = useState(false)
  const [saved, flashSaved] = useFlash(1800)
  const save = useMutation({
    mutationFn: async (name: string) => {
      await api.updateProject(project.id, { name })
      await refresh()
    },
    // The row shows a failure itself.
    meta: { silent: true },
    onSuccess: (_r, name) => {
      // Unless something else was typed in the meantime.
      setDraft((d) => (d?.trim() === name ? null : d))
      flashSaved()
    },
  })
  const commit = () => {
    const name = draft?.trim()
    if (name === undefined || (save.isPending && save.variables === name)) return
    if (name === project.name) return setDraft(null)
    setEmpty(!name)
    if (name) save.mutate(name)
  }
  // Leaving the page is a way of leaving the field too.
  const leave = useRef(() => {})
  useEffect(() => {
    leave.current = commit
  })
  useEffect(() => () => leave.current(), [])
  const problem = empty ? 'It needs a name.' : save.error ? errorMessage(save.error) : undefined
  return (
    <div>
      <Row
        title={<label htmlFor={id}>Name</label>}
        className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full"
      >
        <span className="relative block w-full sm:w-80">
          <Input
            id={id}
            value={draft ?? project.name}
            maxLength={80}
            spellCheck={false}
            autoComplete="off"
            aria-invalid={!!problem || undefined}
            aria-description={problem}
            className="pr-10!"
            onChange={(e) => {
              setDraft(e.target.value)
              setEmpty(false)
              save.reset()
            }}
            onBlur={(e) => {
              // Another window came to the front: the field was not left.
              if (document.activeElement !== e.target) commit()
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commit()
              if (e.key === 'Escape' && draft !== null) {
                e.stopPropagation()
                setDraft(null)
                setEmpty(false)
                save.reset()
              }
            }}
          />
          <span className="pointer-events-none absolute inset-y-0 right-3.5 flex items-center" role="status">
            {save.isPending ? (
              <Spinner className="size-3.5 animate-appear" label="Saving" />
            ) : (
              // Until something else is typed.
              saved &&
              draft === null && (
                <>
                  <DrawnCheck className="text-success" />
                  <span className="sr-only">Saved</span>
                </>
              )
            )}
          </span>
        </span>
      </Row>
      {problem && (
        <p role="alert" className="px-5 pb-3 text-caption break-words text-danger sm:ml-auto sm:w-85 sm:pl-0">
          {problem}
        </p>
      )}
    </div>
  )
}
