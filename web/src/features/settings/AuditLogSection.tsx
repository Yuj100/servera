import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { ErrorState } from '@/components/ui/EmptyState'
import { Select } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { AUDIT_CATEGORIES, INSTALLATION_CATEGORIES, auditActor, auditSentence } from '@/lib/auditLog'
import { cn } from '@/lib/cn'
import { absoluteTime, clockTime, dayLabel } from '@/lib/format'
import { keys, meQuery } from '@/lib/queries'
import type { AuditActor, AuditEntry, Workspace } from '@/lib/types'
import { Initials, Section, listClass } from '@/components/OldPane'

/**
 * Settings → Workspace → Audit log (ADR 0054): every change made through Servera, newest first, by
 * whom and to what. For the workspace's owners and admins; the installation's administrator can
 * add the installation's own entries (servers, settings, upgrades).
 */
export function AuditLogSection({ workspace }: { workspace: Workspace }) {
  const me = useQuery(meQuery)
  const isAdmin = me.data?.user.admin ?? false
  const [category, setCategory] = useState('')
  const [actor, setActor] = useState('')
  const [installation, setInstallation] = useState(false)
  const log = useInfiniteQuery({
    queryKey: keys.auditLog(workspace.id, category, actor, installation),
    queryFn: ({ pageParam }) => api.auditLog(workspace.id, { before: pageParam, category, actor, installation }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  // The people in the log come with its first page; they stay while a filter narrows it.
  const [actors, setActors] = useState<AuditActor[]>([])
  const firstActors = log.data?.pages[0]?.actors
  if (firstActors && firstActors.length > actors.length) setActors(firstActors)

  const entries = log.data?.pages.flatMap((p) => p.entries) ?? []
  const days: Array<{ label: string; items: AuditEntry[] }> = []
  for (const e of entries) {
    const label = dayLabel(e.at)
    if (days[days.length - 1]?.label !== label) days.push({ label, items: [] })
    days[days.length - 1].items.push(e)
  }
  const categories = installation ? [...AUDIT_CATEGORIES, ...INSTALLATION_CATEGORIES] : AUDIT_CATEGORIES

  return (
    <div className="flex flex-col gap-8">
      <div className="flex flex-wrap items-center gap-2">
        <span className="w-48 max-sm:w-full">
          <Select aria-label="What" value={category} onChange={(e) => setCategory(e.target.value)}>
            {categories.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </Select>
        </span>
        <span className="w-48 max-sm:w-full">
          <Select aria-label="Who" value={actor} onChange={(e) => setActor(e.target.value)}>
            <option value="">Everyone</option>
            {actors.map((a) => (
              <option key={a.id} value={a.id ?? ''}>
                {a.name || a.email}
              </option>
            ))}
          </Select>
        </span>
        {isAdmin && (
          <div className="inline-flex rounded-control bg-surface-2 p-0.5" role="radiogroup" aria-label="Whose entries">
            {(
              [
                [false, 'This workspace'],
                [true, 'With the installation'],
              ] as const
            ).map(([v, label]) => (
              <button
                key={label}
                type="button"
                role="radio"
                aria-checked={installation === v}
                onClick={() => {
                  setInstallation(v)
                  if (!v && INSTALLATION_CATEGORIES.some(([c]) => c === category)) setCategory('')
                }}
                className={cn('h-8 rounded-control px-3 text-caption font-medium', installation === v ? 'bg-surface-3 text-fg' : 'text-fg-muted hover:text-fg')}
              >
                {label}
              </button>
            ))}
          </div>
        )}
      </div>

      {log.isPending ? (
        <SkeletonRows rows={6} />
      ) : log.isError ? (
        <ErrorState message={errorMessage(log.error)} onRetry={() => void log.refetch()} />
      ) : entries.length === 0 ? (
        <p className="border-y border-border py-5 text-body text-fg-muted">{category || actor ? 'Nothing matches these filters.' : 'Nothing has been changed yet.'}</p>
      ) : (
        <>
          {days.map((d) => (
            <Section key={d.label} title={d.label}>
              <ul className={listClass}>
                {d.items.map((e) => (
                  <AuditRow key={e.id} entry={e} />
                ))}
              </ul>
            </Section>
          ))}
          {log.hasNextPage && (
            <Button variant="outline" className="self-start" loading={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
              Show Older
            </Button>
          )}
        </>
      )}
    </div>
  )
}

/** One entry: who, what, when. With recorded details, the row folds them out below it. */
function AuditRow({ entry: e }: { entry: AuditEntry }) {
  const [open, setOpen] = useState(false)
  const who = auditActor(e)
  const details = JSON.stringify(e.data, null, 2)
  const hasDetails = details !== '{}' && details !== 'null'
  const line = (
    <>
      <Initials name={e.actor.kind === 'system' ? 'Servera' : e.actor.name || e.actor.email || '?'} src={e.actor.avatar} className="size-7 text-micro" />
      <p className="min-w-0 flex-1 text-body">
        <span className="font-medium">{who}</span> {auditSentence(e)}
        {e.project && <span className="text-fg-muted"> in {e.project}</span>}
      </p>
      <time dateTime={e.at} title={absoluteTime(e.at)} className="shrink-0 text-caption text-fg-muted tabular-nums">
        {clockTime(e.at, { seconds: false })}
      </time>
      <ChevronRight
        className={cn('size-3.5 shrink-0 text-fg-subtle transition-transform', open && 'rotate-90', !hasDetails && 'invisible')}
        aria-hidden
      />
    </>
  )
  return (
    <li>
      {hasDetails ? (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
          className="flex w-full items-center gap-3 px-3 py-2.5 text-left transition-colors hover:bg-surface-2/60"
        >
          {line}
        </button>
      ) : (
        <div className="flex items-center gap-3 px-3 py-2.5">{line}</div>
      )}
      {open && (
        <pre className="mx-3 mb-3 ml-13 max-h-64 overflow-auto rounded-control bg-surface-2 p-3 font-mono text-micro leading-relaxed text-fg-muted">
          {details}
        </pre>
      )}
    </li>
  )
}
