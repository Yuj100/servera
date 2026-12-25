import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { FormError } from '@/components/ui/FormError'
import { api } from '@/lib/api'
import type { Extension } from '@/lib/extensions'
import { keys } from '@/lib/queries'

interface Props {
  extension: Extension
  open: boolean
  onClose: () => void
}

/** Whatever was done to it, all that is shown about it is read again. */
function useOnExtension(run: () => Promise<unknown>, onClose: () => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: run,
    meta: { silent: true }, // shown in the dialog
    onSuccess: onClose,
    onSettled: () => qc.invalidateQueries({ queryKey: keys.extensions }),
  })
}

const asked = (m: { reset: () => void }, onClose: () => void) => (o: boolean) => {
  if (o) return
  m.reset()
  onClose()
}

export function GoBackDialog({ extension: x, open, onClose }: Props) {
  const back = useOnExtension(() => api.extensionBack(x.id), onClose)
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={asked(back, onClose)}
      title={`Go Back from ${x.version}?`}
      description="The version before the last update runs again, with the data it has now."
      confirmLabel="Go Back"
      loading={back.isPending}
      onConfirm={() => back.mutate()}
    >
      {back.error && <FormError error={back.error} />}
    </ConfirmDialog>
  )
}

export function RemoveDialog({ extension: x, open, onClose }: Props) {
  const remove = useOnExtension(() => api.removeExtension(x.id, false), onClose)
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={asked(remove, onClose)}
      title={`Remove ${x.name}?`}
      description="It takes back what it made first. Then it goes, with its data."
      confirmLabel="Remove"
      danger
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
    >
      {remove.error && <FormError error={remove.error} />}
    </ConfirmDialog>
  )
}

export function RemoveAnywayDialog({ extension: x, open, onClose }: Props) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const left = x.left ?? []
  const remove = useMutation({
    mutationFn: () => api.removeExtension(x.id, true),
    meta: { silent: true }, // shown in the dialog
    onSuccess: async () => {
      onClose()
      toast(`${x.name} was removed`)
      await navigate({ to: '/settings/$pane', params: { pane: 'extensions' }, replace: true })
      qc.removeQueries({ queryKey: keys.extension(x.id) })
      void qc.invalidateQueries({ queryKey: keys.extensions })
    },
  })
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={asked(remove, onClose)}
      title={`Remove ${x.name} Anyway?`}
      description={left.length > 0 ? 'Nobody takes this back afterwards:' : 'What it made elsewhere may stay there.'}
      confirmLabel="Remove Anyway"
      danger
      loading={remove.isPending}
      onConfirm={() => remove.mutate()}
    >
      {left.length > 0 && (
        <ul className="-mt-1 flex max-h-48 flex-col gap-1.5 overflow-y-auto text-body">
          {left.map((l) => (
            <li key={l} className="wrap-anywhere">
              {l}
            </li>
          ))}
        </ul>
      )}
      {remove.error && <FormError error={remove.error} />}
    </ConfirmDialog>
  )
}
