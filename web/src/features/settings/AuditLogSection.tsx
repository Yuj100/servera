import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query'
import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { ActionRow, BackHeader, EmptyRow, Group, Groups } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Skeleton, SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { AUDIT_KINDS, auditActor, auditSentence } from '@/lib/auditLog'
import { cn } from '@/lib/cn'
import { absoluteTime, clockTime, dayLabel } from '@/lib/format'
import { keys, useIsAdmin } from '@/lib/queries'
import type { AuditEntry, Workspace } from '@/lib/types'
import { ActorMark } from './activity/ActorMark'
import { EntryDialog } from './activity/EntryDialog'
import { LogFilter } from './activity/LogFilter'

const EVERYTHING = { who: '', kind: '' }

/**
 * Settings → People → Activity Log (ADR 0054): who did what, and when, for the workspace's owners
 * and admins. The installation's administrator reads its own entries (sign-ins, servers, updates)
 * with them.
 */
export function AuditLogSection({ workspace }: { workspace: Workspace }) {
  const isAdmin = useIsAdmin()
  const [narrowed, setNarrowed] = useState(EVERYTHING)
  const [open, setOpen] = useState<AuditEntry>()
  const kinds = AUDIT_KINDS.filter((k) => isAdmin || !k.installation)
  const category = kinds.find((k) => k.id === narrowed.kind)?.actions.join(',') ?? ''
  const log = useInfiniteQuery({
    queryKey: keys.auditLog(workspace.id, category, narrowed.who, isAdmin),
    queryFn: ({ pageParam }) => api.auditLog(workspace.id, { before: pageParam, category, actor: narrowed.who, installation: isAdmin }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    // What was there stays until the narrowed log has come.
    placeholderData: keepPreviousData,
  })
  const days = byDay(log.data?.pages.flatMap((p) => p.entries) ?? [])
  const all = narrowed.who === '' && narrowed.kind === ''
  return (
    <>
      <BackHeader
        title="Activity Log"
        to={{ to: '/settings/$pane', params: { pane: 'people' } }}
        action={(days.length > 0 || !all) && <LogFilter people={log.data?.pages[0].actors ?? []} kinds={kinds} value={narrowed} onChange={setNarrowed} />}
      />
      {log.isPending ? (
        <>
          {/* Where the first day will stand. */}
          <div className="mb-2.5 flex h-8 items-center px-1">
            <Skeleton className="h-3 w-14" />
          </div>
          <SkeletonRows rows={8} mark />
        </>
      ) : log.isError ? (
        <ErrorState message={errorMessage(log.error)} onRetry={() => void log.refetch()} />
      ) : days.length === 0 ? (
        <Group>
          <EmptyRow
            action={
              !all && (
                <Button size="sm" onClick={() => setNarrowed(EVERYTHING)}>
                  Show Everything
                </Button>
              )
            }
          >
            {all ? 'Nothing has been changed yet' : 'Nothing like that has happened'}
          </EmptyRow>
        </Group>
      ) : (
        <Groups className={cn('transition-opacity', log.isPlaceholderData && 'opacity-60')}>
          {days.map((d, i) => (
            <Group key={d.label} title={<span className="text-body font-medium text-fg-muted">{d.label}</span>}>
              {d.entries.map((e) => (
                <LogRow key={e.id} entry={e} onOpen={() => setOpen(e)} />
              ))}
              {log.hasNextPage && i === days.length - 1 && (
                <ActionRow icon={<ChevronDown />} disabled={log.isFetchingNextPage} onPress={() => void log.fetchNextPage()}>
                  Show Older
                </ActionRow>
              )}
            </Group>
          ))}
        </Groups>
      )}
      <EntryDialog entry={open} onClose={() => setOpen(undefined)} />
    </>
  )
}

function byDay(entries: AuditEntry[]) {
  const days: Array<{ label: string; entries: AuditEntry[] }> = []
  for (const e of entries) {
    const label = dayLabel(e.at)
    if (days.at(-1)?.label !== label) days.push({ label, entries: [] })
    days.at(-1)!.entries.push(e)
  }
  return days
}

/** Who, what, when. A long one wraps: what happened is never cut. */
function LogRow({ entry: e, onOpen }: { entry: AuditEntry; onOpen: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className="flex min-h-[52px] w-full items-center gap-4 px-5 py-2.5 text-left text-body transition-colors hover:bg-surface-2/70 focus-visible:-outline-offset-2"
    >
      <ActorMark actor={e.actor} />
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <span className="font-medium">{auditActor(e)}</span> {auditSentence(e)}
        {e.project && e.targetKind !== 'project' && <span className="text-fg-muted"> in {e.project}</span>}
      </span>
      <time dateTime={e.at} title={absoluteTime(e.at)} className="shrink-0 text-fg-muted tabular-nums">
        {clockTime(e.at, { seconds: false })}
      </time>
    </button>
  )
}
