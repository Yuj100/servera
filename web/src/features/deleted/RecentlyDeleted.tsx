import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Box, Ellipsis, FolderKanban, HardDrive, Layers, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { deletedBy, useDeleted, usePutBack } from '@/lib/deleted'
import { bytes, relativeTime, shortDate } from '@/lib/format'
import { keys } from '@/lib/queries'
import type { Deleted } from '@/lib/types'

const KINDS: Record<Deleted['kind'], { icon: LucideIcon; word: string }> = {
  project: { icon: FolderKanban, word: 'Project' },
  environment: { icon: Layers, word: 'Environment' },
  service: { icon: Box, word: 'Service' },
  volume: { icon: HardDrive, word: 'Volume' },
}

/** The quiet way to what was deleted: there only while something can be put back. */
export function RecentlyDeletedLink({ project, className }: { project?: string; className?: string }) {
  const [open, setOpen] = useState(false)
  const any = useDeleted().data?.items.some((d) => !project || d.projectId === project)
  if (!any && !open) return null
  return (
    <div className={className}>
      <button type="button" onClick={() => setOpen(true)} className="h-9 rounded-full px-3.5 text-body text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg">
        Recently Deleted
      </button>
      <RecentlyDeletedDialog open={open} onOpenChange={setOpen} project={project} />
    </div>
  )
}

export function RecentlyDeletedDialog({ open, onOpenChange, project }: { open: boolean; onOpenChange: (o: boolean) => void; project?: string }) {
  const list = useDeleted()
  const items = list.data?.items.filter((d) => !project || d.projectId === project) ?? []
  const [ending, setEnding] = useState<Deleted | null>(null)
  const [asking, setAsking] = useState(false)
  const qc = useQueryClient()
  // With the last one gone from it, the list has nothing left to do.
  const gone = () => items.length < 2 && onOpenChange(false)
  const putBack = usePutBack()
  const end = useMutation({
    mutationFn: (d: Deleted) => api.deleteForGood(d.id),
    onSuccess: (_r, d) => {
      setAsking(false)
      gone()
      toast.success(`${d.name} is gone for good`)
      void qc.invalidateQueries({ queryKey: keys.deleted })
    },
  })
  return (
    <>
      <DialogRoot open={open && !asking} onOpenChange={onOpenChange}>
        <DialogContent title="Recently Deleted" size="lg">
          {list.isError ? (
            <ErrorState message={errorMessage(list.error)} onRetry={() => void list.refetch()} />
          ) : items.length === 0 ? (
            <p className="text-body text-fg-muted">{list.isSuccess && 'Nothing to put back'}</p>
          ) : (
            <ul className="-my-1.5">
              {items.map((d) => (
                <Row
                  key={d.id}
                  item={d}
                  named={!project}
                  left={Date.parse(d.keptUntil) - list.dataUpdatedAt}
                  busy={putBack.isPending && putBack.variables.id === d.id}
                  disabled={putBack.isPending}
                  onPutBack={() => putBack.mutate(d, { onSuccess: gone })}
                  onEnd={() => {
                    setEnding(d)
                    setAsking(true)
                  }}
                />
              ))}
            </ul>
          )}
        </DialogContent>
      </DialogRoot>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={`Delete ${ending?.name} for good?`}
        description="Its data is removed now and cannot be brought back. Backups stay."
        confirmLabel="Delete for Good"
        confirmText={ending?.name}
        danger
        loading={end.isPending}
        onConfirm={() => ending && end.mutate(ending)}
      />
    </>
  )
}

const DAY = 86_400_000

function Row({ item, named, left, busy, disabled, onPutBack, onEnd }: { item: Deleted; named: boolean; left: number; busy: boolean; disabled: boolean; onPutBack: () => void; onEnd: () => void }) {
  const { icon: Icon, word } = KINDS[item.kind]
  const near = left < 3 * DAY
  return (
    <li className="flex h-13 items-center gap-3">
      <Icon className="size-5 shrink-0 stroke-[1.75] text-fg-muted" aria-label={word} />
      <span className="flex min-w-0 flex-1 items-baseline gap-2.5">
        <span className="truncate text-body font-medium">{item.name}</span>
        {/* A phone has room for one more word, and when it goes is the one that matters. */}
        {named && item.kind !== 'project' && <span className={cn('min-w-0 shrink-[3] truncate text-caption text-fg-subtle', near && 'max-sm:hidden')}>{item.project}</span>}
      </span>
      {/* When it goes is worth a word only once it is near. */}
      {near && <span className="shrink-0 text-caption text-warning">{left < DAY ? 'Last day' : `${Math.floor(left / DAY)} ${left < 2 * DAY ? 'day' : 'days'} left`}</span>}
      <Button size="sm" loading={busy} disabled={disabled} onClick={onPutBack}>
        Put Back
      </Button>
      <MenuRoot>
        <MenuTrigger asChild>
          <IconButton label={`More for ${item.name}`} tooltip={false} className="-mr-2 -ml-1.5">
            <Ellipsis className="size-4" />
          </IconButton>
        </MenuTrigger>
        <MenuContent>
          <div className="px-2.5 py-1.5 text-caption leading-relaxed text-fg-muted">
            <p>
              Deleted {relativeTime(item.deletedAt)}
              {deletedBy(item)}
            </p>
            <p>
              {item.bytes > 0 && `${bytes(item.bytes)}, `}
              {item.bytes > 0 ? 'kept' : 'Kept'} until {shortDate(item.keptUntil)}
            </p>
          </div>
          <MenuSeparator />
          <MenuItem danger onSelect={onEnd}>
            Delete for Good…
          </MenuItem>
        </MenuContent>
      </MenuRoot>
    </li>
  )
}
