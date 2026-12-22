import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import type { DBTable } from '@/lib/types'
import { FindField } from './FindField'
import { tableId, useNarrow } from './place'

/** From this many names on, a field to find one. */
const MANY = 12

const kindWord = (t: DBTable) => (t.kind === 'view' || t.kind === 'materialized' ? 'view' : t.kind === 'foreign' ? 'foreign' : undefined)

/** The tables of a database, or a MongoDB's collections: their names, by schema when there are several. */
export function NameList({
  label,
  find,
  projectId,
  tables,
  open,
  edited,
}: {
  label: string
  /** What the field says: "Find a table". */
  find: string
  projectId: string
  tables: DBTable[] | undefined
  open: string | undefined
  /** Tables with changes that are not applied yet. */
  edited?: ReadonlySet<string>
}) {
  const [text, setText] = useState('')
  const narrow = useNarrow()
  const groups = useMemo(() => {
    const wanted = text.trim().toLowerCase()
    const by = new Map<string, DBTable[]>()
    for (const t of tables ?? []) {
      if (wanted && !tableId(t).toLowerCase().includes(wanted)) continue
      by.set(t.schema, [...(by.get(t.schema) ?? []), t])
    }
    return [...by]
  }, [tables, text])
  const several = new Set(tables?.map((t) => t.schema)).size > 1

  if (!tables) {
    return (
      <div role="status" aria-label="Loading" className="flex flex-col gap-0.5 pr-3 pl-5 animate-appear">
        {['w-24', 'w-32', 'w-20', 'w-28', 'w-16'].map((w) => (
          <span key={w} className="flex h-9 items-center px-3.5">
            <Skeleton className={cn('h-3', w)} />
          </span>
        ))}
      </div>
    )
  }
  return (
    <nav
      aria-label={label}
      className="flex h-full flex-col overflow-y-auto overscroll-contain pr-3 pb-(--foot) pl-5"
      onKeyDown={(e) => {
        // The arrows go from name to name.
        const by = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
        if (!by) return
        const names = [...e.currentTarget.querySelectorAll<HTMLElement>('a')]
        names[names.indexOf(document.activeElement as HTMLElement) + by]?.focus()
        e.preventDefault()
      }}
    >
      {tables.length > MANY && (
        <div className="sticky top-0 z-10 bg-bg pb-2">
          <FindField label={find} value={text} onChange={setText} />
        </div>
      )}
      {groups.map(([schema, names]) => (
        <div key={schema} role="group" aria-label={several ? schema : undefined} className="flex shrink-0 flex-col gap-0.5 not-last:pb-4">
          {several && <h3 className="truncate px-3.5 pb-1 font-sans text-caption text-fg-subtle">{schema}</h3>}
          {names.map((t) => {
            const id = tableId(t)
            const current = id === open
            return (
              <Link
                key={id}
                to="/projects/$projectId"
                params={{ projectId }}
                search={(prev) => ({ ...prev, section: undefined, open: id })}
                replace={!narrow}
                draggable={false}
                aria-current={current ? 'page' : undefined}
                className={cn(
                  'flex h-9 shrink-0 items-center gap-2 rounded-full px-3.5 text-body font-medium transition-colors max-md:h-11',
                  current ? 'bg-surface-2 text-fg' : 'text-fg-muted hover:text-fg max-md:text-fg',
                )}
              >
                <span className="truncate">{t.name}</span>
                {kindWord(t) && <span className="shrink-0 text-micro font-normal text-fg-subtle">{kindWord(t)}</span>}
                {edited?.has(id) && <span role="img" aria-label="Changed" className="ml-auto size-2 shrink-0 rounded-full bg-change" />}
              </Link>
            )
          })}
        </div>
      ))}
      {groups.length === 0 && text && <p className="px-3.5 py-2 text-body text-fg-muted">No name matches</p>}
    </nav>
  )
}
