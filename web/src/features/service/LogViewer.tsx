import { Download } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { cn } from '@/lib/cn'
import { stripAnsi } from '@/lib/logStreams'
import { saveFile } from '../logs/exportLines'
import type { Column, Line } from '../logs/line'
import { Lines } from '../logs/Lines'
import { SearchField } from '../logs/SearchField'

export interface LogEntry {
  key: string
  ts: string
  /** stdout, stderr, build or system: system lines (Servera's own) are set apart. */
  stream: string
  text: string
  source?: string
  /** What the line says about itself, as the server read it. */
  level?: 'error' | 'warn' | 'info' | 'debug'
}

const SOURCE: Column[] = [{ id: 'source', width: '4ch' }]

/**
 * A log that is at hand from its first line to its last, a build for one: the lines of Logs with a
 * search over them. It has no frame, so it stands in one that has a height.
 */
export function LogViewer({
  lines,
  toolbar,
  emptyText,
  status,
  className,
  filename = 'logs.txt',
}: {
  lines: LogEntry[]
  toolbar?: ReactNode
  emptyText: ReactNode
  status?: ReactNode
  className?: string
  filename?: string
}) {
  const [q, setQ] = useState('')
  const needle = q.toLowerCase()
  const shown = useMemo(() => (needle ? lines.filter((l) => l.text.toLowerCase().includes(needle)) : lines), [lines, needle])
  const drawn = useMemo(
    () =>
      shown.map((l): Line => ({
        key: l.key,
        ts: l.ts,
        text: stripAnsi(l.text),
        place: l.source ?? '',
        cells: l.source ? { source: l.source } : undefined,
        error: l.level === 'error',
        aside: l.stream === 'system',
      })),
    [shown],
  )
  const words = useMemo(() => (q ? [q] : []), [q])
  const sources = lines.some((l) => l.source)
  return (
    <div className={cn('flex min-h-0 flex-1 flex-col', className)}>
      <div className="flex shrink-0 items-center gap-2">
        <div className="min-w-0 flex-1">
          <SearchField className="max-w-[560px]" value={q} onSearch={setQ} placeholder="Search" />
        </div>
        {toolbar}
        <IconButton
          label="Download"
          disabled={shown.length === 0}
          onClick={() => saveFile(filename, shown.map((l) => `${l.ts} ${l.text}`).join('\n'), 'text/plain')}
          className="bg-surface-2 hover:bg-surface-3"
        >
          <Download className="size-4" />
        </IconButton>
      </div>
      {/* As wide as the page: it goes over the room at its sides, and keeps a height where the page gives none. */}
      <div className="-mx-4 mt-3 flex min-h-[calc(100dvh-340px)] flex-1 sm:-mx-7">
        {shown.length ? (
          <Lines label="Log" lines={drawn} columns={sources ? SOURCE : undefined} words={words} />
        ) : (
          <div className="flex flex-1 items-center justify-center px-6 pb-(--foot) text-center text-body text-fg-muted">{needle && lines.length ? 'Nothing matches' : emptyText}</div>
        )}
      </div>
      {status && <div className="flex shrink-0 items-center gap-2 pt-2 text-caption text-fg-muted">{status}</div>}
    </div>
  )
}
