import { useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Segmented } from '@/components/ui/Tabs'
import { errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { count, pluralize } from '@/lib/format'
import type { LogPage } from '@/lib/types'
import { type Format, FORMATS, MOST, readAll, saveFile, written } from './exportLines'

/** The moment, on this clock, as a file name can have it: "2026-12-22-14-02". */
function stamp(): string {
  const now = new Date()
  return new Date(now.getTime() - now.getTimezoneOffset() * 60_000).toISOString().slice(0, 16).replace(/[T:]/g, '-')
}

/** The lines of a search as a file, or on the clipboard: all of its span, not only what the list has read. */
export function DownloadDialog({
  open,
  onClose,
  name,
  span,
  total,
  page,
}: {
  open: boolean
  onClose: () => void
  /** What the file is called, without its ending. */
  name: string
  span: string
  /** How many lines there are, once that is known. */
  total?: number
  page: (before: string | undefined) => Promise<LogPage>
}) {
  const [format, setFormat] = useState<Format>('text')
  const [read, setRead] = useState<{ n: number; to: 'file' | 'clipboard' } | null>(null)
  const [error, setError] = useState<unknown>()
  /** The dialog a reading belongs to: closing it gives the reading up. */
  const turn = useRef(0)
  const all = total === undefined ? undefined : Math.min(total, MOST)

  const close = () => {
    turn.current++
    setRead(null)
    setError(undefined)
    onClose()
  }
  const go = async (to: 'file' | 'clipboard') => {
    const mine = ++turn.current
    setError(undefined)
    setRead({ n: 0, to })
    try {
      const lines = await readAll(page, (n) => {
        if (mine !== turn.current) return false
        setRead({ n, to })
      })
      if (mine !== turn.current) return
      const f = FORMATS.find((x) => x.id === format)!
      const text = written(lines, format)
      if (to === 'file') saveFile(`${name}-${stamp()}.${f.ending}`, text, f.type)
      else if (!(await copyText(text, pluralize(lines.length, 'line')))) return setRead(null)
      close()
    } catch (e) {
      if (mine !== turn.current) return
      setRead(null)
      setError(e)
    }
  }

  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent title="Download">
        <Segmented label="Format" value={format} onChange={setFormat} options={FORMATS.map((f) => ({ value: f.id, label: f.name }))} />
        <p className="mt-4 text-body text-fg-muted tabular-nums" aria-live="polite">
          {read && all !== undefined && all > 1000
            ? `${count(read.n)} of ${pluralize(all, 'line')}`
            : all === undefined
              ? span
              : `${total! > MOST ? `The newest ${count(MOST)} of ${count(total!)} lines` : pluralize(all, 'line')} · ${span}`}
        </p>
        {error !== undefined && (
          <div className="mt-3">
            <ErrorState message={errorMessage(error)} />
          </div>
        )}
        <DialogFooter>
          <Button loading={read?.to === 'clipboard'} disabled={!!read || all === 0} onClick={() => void go('clipboard')}>
            Copy
          </Button>
          <Button variant="primary" loading={read?.to === 'file'} disabled={!!read || all === 0} onClick={() => void go('file')}>
            Download
          </Button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}
