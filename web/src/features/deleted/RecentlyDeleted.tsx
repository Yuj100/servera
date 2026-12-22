import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Box, Ellipsis, FolderKanban, HardDrive, Layers, type LucideIcon } from 'lucide-react'
import { useRef, useState } from 'react'
import { toast } from 'sonner'
import { ServiceIcon } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { deletedBy, useDeleted, usePutBack } from '@/lib/deleted'
import { absoluteTime, bytes, dayTime, pluralize, relativeTime, shortDate } from '@/lib/format'
import { DOUBLE_CLICK } from '@/lib/motion'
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
  // The next one takes the place of the one put back: the second half of a double click is not for it.
  const pressed = useRef(-DOUBLE_CLICK)
  const end = useMutation({
    mutationFn: (d: Deleted) => api.deleteForGood(d.id),
    onSuccess: (_r, d) => {
      setAsking(false)
      gone()
      toast.success(`${d.name} is gone for good`)
      void qc.invalidateQueries({ queryKey: keys.deleted })
    },
  })
  const daysLeft = (d: Deleted) => Math.floor((Date.parse(d.keptUntil) - list.dataUpdatedAt) / DAY)
  return (
    <>
      <DialogRoot open={open && !asking} onOpenChange={onOpenChange}>
        <DialogContent title="Recently Deleted" size="lg">
          {list.isError ? (
            <PageError title="What was deleted could not be read" error={list.error} onRetry={list.refetch} className="py-8" />
          ) : items.length === 0 ? (
            <p className="text-body text-fg-muted">{list.isSuccess && 'Nothing to put back'}</p>
          ) : (
            <ul className="-my-1.5">
              {items.map((d) => (
                <Row
                  key={d.id}
                  item={d}
                  named={!project}
                  twin={items.some((o) => o !== d && o.kind === d.kind && o.name === d.name && (d.kind === 'project' || o.projectId === d.projectId) && daysLeft(o) === daysLeft(d))}
                  left={daysLeft(d)}
                  busy={putBack.isPending && putBack.variables.id === d.id}
                  disabled={putBack.isPending}
                  onPutBack={(at) => {
                    if (at - pressed.current < DOUBLE_CLICK) return
                    pressed.current = at
                    putBack.mutate(d, { onSuccess: gone })
                  }}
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
        title={`Delete ${ending?.name} for Good?`}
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

function Row({
  item,
  named,
  twin,
  left,
  busy,
  disabled,
  onPutBack,
  onEnd,
}: {
  item: Deleted
  named: boolean
  /** Another one has the same name and as long to go: when it was deleted tells them apart. */
  twin: boolean
  /** Whole days until it is gone for good. */
  left: number
  busy: boolean
  disabled: boolean
  onPutBack: (at: number) => void
  onEnd: () => void
}) {
  const { icon: Icon, word } = KINDS[item.kind]
  // What is cut is at the end, so what tells it apart goes first.
  const where = [twin && dayTime(item.deletedAt), named && item.kind !== 'project' && item.project].filter(Boolean).join(', ')
  const time = left < 1 ? 'Last day' : `${pluralize(left, 'day')} left`
  const tone = left < 3 && 'text-warning'
  const when = `Deleted ${absoluteTime(item.deletedAt)}`
  return (
    <li className="flex min-h-13 items-center gap-3 max-sm:min-h-15">
      <span className="grid w-6 shrink-0 place-items-center">{item.mark ? <ServiceIcon service={item.mark} size="sm" /> : <Icon className="size-5 stroke-[1.75] text-fg-muted" aria-hidden />}</span>
      <span className="sr-only">{word}</span>
      <span className="flex min-w-0 flex-1 max-sm:flex-col sm:items-baseline sm:gap-2.5">
        <span className="truncate text-body font-medium">{item.name}</span>
        <span className="min-w-0 truncate text-caption text-fg-subtle sm:shrink-[3]">
          {/* On a phone the name has the line to itself. */}
          <span title={when} className={cn('sm:hidden', tone)}>
            {time}
          </span>
          {where && <span className="sm:hidden">, </span>}
          {where}
        </span>
      </span>
      <span title={when} className={cn('shrink-0 text-caption max-sm:hidden', tone || 'text-fg-subtle')}>
        {time}
      </span>
      <Button size="sm" loading={busy} disabled={disabled} onClick={(e) => onPutBack(e.timeStamp)}>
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
