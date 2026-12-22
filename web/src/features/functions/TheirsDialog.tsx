import { Button } from '@/components/ui/Button'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { cn } from '@/lib/cn'
import type { CodeFile } from '@/lib/types'
import { linesBetween } from './draft'

/** A file somebody else saved while it was changed here: theirs and yours, line by line, and which one stays. */
export function TheirsDialog({
  open,
  onClose,
  paths,
  theirs,
  mine,
  onTheirs,
  onMine,
}: {
  open: boolean
  onClose: () => void
  paths: string[]
  theirs: CodeFile[]
  mine: CodeFile[]
  onTheirs: () => void
  onMine: () => void
}) {
  const of = (files: CodeFile[], path: string) => files.find((f) => f.path === path)?.content ?? ''
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Changed Meanwhile" description="Somebody saved this code while you wrote. Red is theirs, green is yours." className="sm:max-w-2xl">
        <div className="flex max-h-[50vh] flex-col gap-5 overflow-y-auto">
          {paths.map((path) => (
            <section key={path} aria-label={path} className="min-w-0">
              <h3 className="mb-1.5 text-body font-medium">{path}</h3>
              <pre className="font-mono text-caption leading-relaxed break-words whitespace-pre-wrap">
                {linesBetween(of(theirs, path), of(mine, path)).map((l, i) => (
                  <span key={i} className={cn('block px-2', l.is === 'theirs' && 'bg-danger-soft text-danger', l.is === 'mine' && 'bg-success-soft text-success', l.is === 'gap' && 'text-fg-subtle')}>
                    <span aria-label={l.is === 'theirs' ? 'Theirs' : l.is === 'mine' ? 'Yours' : undefined}>{l.is === 'theirs' ? '− ' : l.is === 'mine' ? '+ ' : '  '}</span>
                    {l.text || ' '}
                  </span>
                ))}
              </pre>
            </section>
          ))}
        </div>
        <DialogFooter>
          <Button onClick={onTheirs}>Use Theirs</Button>
          <Button variant="primary" onClick={onMine}>
            Keep Mine
          </Button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  )
}
