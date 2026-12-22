import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { LogoPicker } from '@/components/LogoPicker'
import { DoneButton } from '@/components/ui/DoneButton'
import { CopyField } from '@/components/ui/CopyField'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Field, Input, Select, Switch, Textarea } from '@/components/ui/Input'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { useFlash } from '@/lib/motion'
import { keys } from '@/lib/queries'
import type { Project } from '@/lib/types'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { SectionHeader } from './SettingsPage'

export function GeneralSection({ project }: { project: Project }) {
  const [name, setName] = useState(project.name)
  const [description, setDescription] = useState(project.description)
  const qc = useQueryClient()
  const [saved, flashSaved] = useFlash()
  const refresh = () =>
    Promise.all([qc.invalidateQueries({ queryKey: keys.project(project.id) }), qc.invalidateQueries({ queryKey: keys.projects })])
  const save = useMutation({
    mutationFn: () => api.updateProject(project.id, { name: name.trim(), description }),
    onSuccess: () => {
      void refresh()
      flashSaved()
    },
  })
  const dirty = name.trim() !== project.name || description !== project.description
  return (
    <>
      <SectionHeader
        title="General"
        info="The logo is shown next to the project's name everywhere: the bar, the project switcher, Projects and search. Any image is cropped to a square from its centre."
      />
      <div className="flex items-start gap-6">
        <LogoPicker
          logo={project.logo}
          label={project.name}
          upload={(png) => api.setProjectLogo(project.id, png).then(refresh)}
          remove={() => api.deleteProjectLogo(project.id).then(refresh)}
        />
        <form
          className="flex min-w-0 flex-1 flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          <Field label="Name" htmlFor="ps-name">
            <Input id="ps-name" required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Description" htmlFor="ps-desc">
            <Textarea id="ps-desc" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
          </Field>
          <Field label="Project ID" htmlFor="ps-id">
            <CopyField id="ps-id" value={project.id} label="Copy project ID" />
          </Field>
          <div className="flex justify-end">
            <DoneButton type="submit" variant="primary" disabled={!saved && (!dirty || !name.trim())} loading={save.isPending} done={saved} doneLabel="Saved">
              Save Changes
            </DoneButton>
          </div>
        </form>
      </div>
      <GitHubBuildLogs project={project} />
      <MoveProject project={project} />
    </>
  )
}

/**
 * A failed build's last lines in its GitHub check run (ADR 0064): off unless chosen, and only for
 * private repositories, since everyone who reads the repository reads the check.
 */
function GitHubBuildLogs({ project }: { project: Project }) {
  const qc = useQueryClient()
  const set = useMutation({
    mutationFn: (on: boolean) => api.updateProject(project.id, { githubBuildLogs: on }),
    onSuccess: (p) => {
      void qc.invalidateQueries({ queryKey: keys.project(project.id) })
      toast.success(p.githubBuildLogs ? 'Failed builds show their log on GitHub' : 'Build logs stay in Servera')
    },
  })
  return (
    <div className="mt-12 flex flex-col gap-3">
      <h3 className="text-subtitle font-semibold">GitHub</h3>
      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <p className="text-body font-medium">Build logs on GitHub</p>
          <p className="mt-0.5 text-body text-fg-muted">
            A failed build's last 50 lines in its check, for everyone who can read the repository. Private repositories only.
          </p>
        </div>
        <Switch label="Build logs on GitHub" checked={project.githubBuildLogs} disabled={set.isPending} onChange={(on) => set.mutate(on)} />
      </div>
    </div>
  )
}

/**
 * Move to another workspace (ADR 0042): offered once the user has another workspace they
 * administer. Nothing the project runs changes; only who sees it.
 */
function MoveProject({ project }: { project: Project }) {
  const { workspaces } = useWorkspace()
  const targets = workspaces.filter((w) => w.id !== project.workspaceId && (w.role === 'owner' || w.role === 'admin'))
  const [to, setTo] = useState('')
  const [confirm, setConfirm] = useState(false)
  const qc = useQueryClient()
  const target = targets.find((w) => w.id === to)
  const move = useMutation({
    mutationFn: () => api.moveProject(project.id, to),
    onSuccess: async () => {
      setCurrentWorkspace(to)
      await Promise.all([qc.invalidateQueries({ queryKey: keys.project(project.id) }), qc.invalidateQueries({ queryKey: keys.projects })])
      setConfirm(false)
      setTo('')
      toast.success(`${project.name} moved to ${target?.name}`)
    },
  })
  if (targets.length === 0) return null
  const here = workspaces.find((w) => w.id === project.workspaceId)
  return (
    <div className="mt-12 flex flex-col gap-3">
      <h3 className="text-subtitle font-semibold">Workspace</h3>
      <div className="flex flex-col gap-3">
        <p className="text-body text-fg-muted">
          In <span className="font-medium text-fg">{here?.name ?? 'another workspace'}</span>. Moving it changes who can see it; its
          services, domains and data stay as they are.
        </p>
        <div className="flex items-center gap-3">
          <Select aria-label="Move to workspace" value={to} onChange={(e) => setTo(e.target.value)} className="max-w-xs">
            <option value="">Choose a workspace…</option>
            {targets.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </Select>
          <Button disabled={!to} onClick={() => setConfirm(true)}>
            Move
          </Button>
        </div>
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={`Move ${project.name} to ${target?.name}?`}
        description="Its services, domains, volumes and deployments stay as they are; people in that workspace will see it."
        confirmLabel="Move"
        loading={move.isPending}
        onConfirm={() => move.mutate()}
      />
    </div>
  )
}
