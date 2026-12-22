import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Box, Ellipsis, Folder, HardDrive, Layers, Trash2, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { deletedBy, useDeleted, usePutBack } from '@/lib/deleted'
import { bytes, relativeTime, shortDate } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Deleted } from '@/lib/types'

const KINDS: Record<Deleted['kind'], { icon: LucideIcon; word: string }> = {
  project: { icon: Folder, word: 'Project' },
  environment: { icon: Layers, word: 'Environment' },
  service: { icon: Box, word: 'Service' },
  volume: { icon: HardDrive, word: 'Volume' },
}

/** The quiet way to what was deleted: there only while something can be put back. */
export function RecentlyDeletedLink({ project, className }: { project?: string; className?: string }) {
  const [open, setOpen] = useState(false)
  const items = useDeleted().data?.items.filter((d) => !project || d.projectId === project) ?? []
  if (items.length === 0 && !open) return null
  return (
    <div className={className}>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="inline-flex h-9 items-center gap-2 rounded-control px-3 text-body font-medium text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg"
      >
        <Trash2 className="size-4" aria-hidden />
        Recently Deleted
        <span className="text-fg-subtle tabular-nums">{items.length}</span>
      </button>
      <RecentlyDeletedDialog open={open} onOpenChange={setOpen} project={project} />
    </div>
  )
}

export function RecentlyDeletedDialog({ open, onOpenChange, project }: { open: boolean; onOpenChange: (o: boolean) => void; project?: string }) {
  const list = useDeleted()
  const items = list.data?.items.filter((d) => !project || d.projectId === project) ?? []
  const putBack = usePutBack()
  const qc = useQueryClient()
  const [ending, setEnding] = useState<Deleted | null>(null)
  const end = useMutation({
    mutationFn: (d: Deleted) => api.deleteForGood(d.id),
    onSuccess: (_r, d) => {
      setEnding(null)
      toast.success(`${d.name} is gone for good`)
      void qc.invalidateQueries({ queryKey: keys.deleted })
    },
  })
  return (
    <>
      <DialogRoot open={open && !ending} onOpenChange={onOpenChange}>
        <DialogContent title="Recently Deleted" size="lg">
          {items.length === 0 ? (
            <p className="px-6 pt-6 pb-14 text-center text-body text-fg-muted">{list.isError ? errorMessage(list.error) : 'Nothing to put back'}</p>
          ) : (
            <ul className="-mb-2 divide-y divide-border border-t border-border">
              {items.map((d) => {
                const { icon: Icon, word } = KINDS[d.kind]
                const busy = putBack.isPending && putBack.variables.id === d.id
                return (
                  <li key={d.id} className="flex min-h-[72px] items-center gap-3 py-3 sm:gap-4">
                    <Icon className="size-5 shrink-0 text-fg-muted" aria-label={word} />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-lead font-medium">{d.name}</p>
                      <p className="mt-0.5 text-caption text-fg-muted sm:truncate">
                        {[d.kind === 'project' ? '' : d.project, d.bytes > 0 ? bytes(d.bytes) : '', relativeTime(d.deletedAt) + deletedBy(d)].filter(Boolean).join(' · ')}
                      </p>
                    </div>
                    <span className="hidden shrink-0 text-caption text-fg-subtle tabular-nums sm:block">Until {shortDate(d.keptUntil)}</span>
                    <Button size="sm" loading={busy} disabled={putBack.isPending} onClick={() => putBack.mutate(d)}>
                      Put Back
                    </Button>
                    <MenuRoot>
                      <MenuTrigger asChild>
                        <IconButton label={`More for ${d.name}`} tooltip={false} className="-mr-2 -ml-2">
                          <Ellipsis className="size-4" />
                        </IconButton>
                      </MenuTrigger>
                      <MenuContent>
                        <MenuItem danger onSelect={() => setEnding(d)}>
                          Delete for Good…
                        </MenuItem>
                      </MenuContent>
                    </MenuRoot>
                  </li>
                )
              })}
            </ul>
          )}
        </DialogContent>
      </DialogRoot>
      <ConfirmDialog
        open={ending !== null}
        onOpenChange={(o) => !o && setEnding(null)}
        title={`Delete ${ending?.name} for good?`}
        description="Its data is removed from the servers now, and nothing brings it back. Backups stay where they are."
        confirmLabel="Delete for Good"
        confirmText={ending?.name}
        danger
        loading={end.isPending}
        onConfirm={() => ending && end.mutate(ending)}
      />
    </>
  )
}
