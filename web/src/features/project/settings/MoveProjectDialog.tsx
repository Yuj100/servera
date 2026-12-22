import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Select } from '@/components/ui/Input'
import { api, errorMessage } from '@/lib/api'
import { keys } from '@/lib/queries'
import type { Project, Workspace } from '@/lib/types'
import { setCurrentWorkspace } from '@/lib/workspace'

/** Moving a project to another workspace (ADR 0042): nothing it runs changes, only who sees it. */
export function MoveProjectDialog({ project, from, to, open, onClose }: { project: Project; from?: string; to: Workspace[]; open: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const [chosen, setChosen] = useState(to[0]?.id)
  const target = to.find((w) => w.id === chosen)
  const several = to.length > 1
  const move = useMutation({
    mutationFn: async (id: string) => {
      await api.moveProject(project.id, id)
      // The dashboard follows it: here, it would no longer be on the list.
      setCurrentWorkspace(id)
      await Promise.all([qc.invalidateQueries({ queryKey: keys.project(project.id) }), qc.invalidateQueries({ queryKey: keys.projects })])
    },
    // The dialog shows a failure itself.
    meta: { silent: true },
    onSuccess: onClose,
  })
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={several ? `Move ${project.name}?` : `Move ${project.name} to ${target?.name}?`}
      description={`The people of ${from ?? 'this workspace'} no longer see it, those of ${several ? 'the other workspace' : target?.name} do. What it runs stays as it is.`}
      confirmLabel="Move"
      loading={move.isPending}
      onConfirm={() => chosen && move.mutate(chosen)}
    >
      {several && (
        <Field label="To" htmlFor="move-to">
          <Select id="move-to" value={chosen} onChange={(e) => setChosen(e.target.value)}>
            {to.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
      {move.error && <ErrorState message={errorMessage(move.error)} />}
    </ConfirmDialog>
  )
}
