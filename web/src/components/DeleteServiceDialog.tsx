import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { ErrorDetails } from '@/components/ui/ErrorDetails'
import { api, errorMessage, finalBackupFailure } from '@/lib/api'
import { expectDeleted, sayDeleted, useWayBack } from '@/lib/deleted'
import { who } from '@/lib/format'
import { canvasQuery, keys, useProject } from '@/lib/queries'
import type { Service } from '@/lib/types'

type Deleted = Pick<Service, 'id' | 'name' | 'kind'>

/**
 * One plain question before a service is deleted, which can be put back for a week (ADR 0100). A
 * database is backed up first; when that fails nothing is deleted, and the dialog says why and asks
 * whether to go on without it.
 */
export function DeleteServiceDialog({
  service: asked,
  projectId,
  open,
  onOpenChange,
  onDeleted,
}: {
  service: Deleted | null
  projectId: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onDeleted?: () => void
}) {
  const qc = useQueryClient()
  const [failed, setFailed] = useState<{ says: string; backup: string | null } | null>(null)
  const [service, setService] = useState(asked)
  const [wasOpen, setWasOpen] = useState(open)
  // It keeps its words while it leaves, and asked again it starts from the first question.
  if (asked && asked !== service) setService(asked)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setFailed(null)
  }
  const del = useMutation({
    mutationFn: ({ s, skipFinalBackup }: { s: Deleted; skipFinalBackup: boolean }) => api.deleteService(s.id, s.name, skipFinalBackup),
    meta: { silent: true }, // the dialog shows a failure itself
    onMutate: ({ s }) => expectDeleted(s.id),
    onError: (err, { s }) => {
      expectDeleted(s.id, false)
      setFailed({ says: errorMessage(err), backup: finalBackupFailure(err) })
    },
    onSuccess: (_d, { s }) => {
      onOpenChange(false)
      sayDeleted(qc, s)
      onDeleted?.()
      void qc.invalidateQueries({ queryKey: keys.projectCanvases(projectId) })
      void qc.invalidateQueries({ queryKey: keys.projects })
    },
  })
  const back = useWayBack(service?.name)
  const { users, everywhere } = useReach(projectId, service?.id, open)
  if (!service) return null

  const question = { open, onOpenChange, danger: true, loading: del.isPending }
  return failed?.backup ? (
    <ConfirmDialog
      {...question}
      warning
      title={`Delete ${service.name} Without a Backup?`}
      description={`Backing it up failed, so nothing was deleted yet. ${back.confirmText ? 'Deleted now, every change since its last backup is lost.' : back.says}`}
      confirmLabel="Delete Without Backup"
      onConfirm={() => del.mutate({ s: service, skipFinalBackup: true })}
    >
      <ErrorDetails text={failed.backup} />
    </ConfirmDialog>
  ) : (
    <ConfirmDialog
      {...question}
      title={`Delete ${service.name}?`}
      description={[
        users.length > 0 && `${who(users)} ${users.length === 1 ? 'uses' : 'use'} it.`,
        `${service.kind === 'database' ? 'It is backed up once more, then stops' : 'It stops'}${everywhere ? ' in every environment' : ''}.`,
        back.says,
      ]
        .filter(Boolean)
        .join(' ')}
      confirmLabel="Delete"
      confirmText={back.confirmText}
      onConfirm={() => del.mutate({ s: service, skipFinalBackup: false })}
    >
      {failed && <ErrorState message={failed.says} />}
    </ConfirmDialog>
  )
}

/** Who loses it: the services that use it, in any environment, and whether it is in more than one of them. */
function useReach(projectId: string, id: string | undefined, open: boolean): { users: string[]; everywhere: boolean } {
  const project = useProject(open ? projectId : '')
  const environments = project.data?.environments ?? []
  // A pull request's preview has what its base has.
  const lasting = environments.filter((e) => !e.preview)
  const canvases = useQueries({ queries: lasting.map((e) => ({ ...canvasQuery(projectId, e.id), enabled: open, staleTime: 30_000 })) }).flatMap((q) => q.data ?? [])
  const users = canvases.flatMap((c) => {
    const from = new Set(c.connections.filter((x) => x.to === id).map((x) => x.from))
    // Its standby follows it, and goes with it.
    return c.services.filter((s) => from.has(s.service.id) && s.service.standbyOf !== id).map((s) => s.service.name)
  })
  const places = canvases.filter((c) => c.services.some((s) => s.service.id === id)).length + (environments.length - lasting.length)
  return { users: [...new Set(users)], everywhere: places > 1 }
}
