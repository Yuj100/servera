import { Ellipsis } from 'lucide-react'
import type { ReactNode } from 'react'
import type { Tone } from '@/components/Pane'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import type { Headline } from './words'

const dot: Record<Tone, string> = { success: 'bg-success', warning: 'bg-warning', danger: 'bg-danger', neutral: 'bg-fg-subtle', change: 'bg-change' }

/**
 * From when the data can be brought back, or what stands in the way of it, with the one thing to do
 * about it; then, in a line, what else is known. On a phone the button comes after the words.
 */
export function Head({ says, likely, onTests, action, menu }: { says: Headline | undefined; /** How long what it says is likely to be, while that is not known. */ likely?: 'short' | 'long'; onTests?: () => void; action?: ReactNode; menu?: ReactNode }) {
  return (
    <header className="grid grid-cols-1 gap-x-6 sm:grid-cols-[minmax(0,1fr)_auto]">
      {says ? <Says h={says} onTests={onTests} /> : <Waiting long={likely === 'long'} />}
      {(action || menu) && (
        <div className="flex items-center gap-2 max-sm:mt-5 sm:col-start-2 sm:row-start-1 sm:self-start">
          {action}
          {menu && (
            <MenuRoot>
              <MenuTrigger asChild>
                <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
                  <Ellipsis className="size-[18px]" />
                </IconButton>
              </MenuTrigger>
              <MenuContent>{menu}</MenuContent>
            </MenuRoot>
          )}
        </div>
      )}
    </header>
  )
}

function Says({ h, onTests }: { h: Headline; onTests?: () => void }) {
  return (
    <>
      <h1 className="flex items-start gap-3.5 text-heading leading-tight font-semibold tracking-[-0.025em]" aria-live="polite">
        <span aria-hidden className={cn('mt-[11.5px] size-3 shrink-0 rounded-full', dot[h.tone], h.busy && 'animate-pulse-dot')} />
        <span className="min-w-0 text-balance">
          {h.title}
          {h.aside && <span className="ml-3 text-lead font-normal tracking-normal text-fg-muted tabular-nums">{h.aside}</span>}
        </span>
      </h1>
      {(h.trouble || h.facts.length > 0) && (
        <div className="mt-1.5 flex flex-col gap-1.5 pl-[26px] text-body leading-relaxed sm:col-span-2">
          {h.trouble && <p className="break-words whitespace-pre-line text-danger">{h.trouble.reason || 'The server gave no reason.'}</p>}
          {h.facts.length > 0 && (
            <p className="text-fg-muted max-sm:flex max-sm:flex-col">
              {h.facts.map((f, i) => (
                <span key={f.id}>
                  {i > 0 && <span className="px-1.5 text-fg-subtle max-sm:hidden"> · </span>}
                  {f.id === 'test' ? (
                    <button type="button" onClick={onTests} className="rounded-xs text-left transition-colors hover:text-fg">
                      {f.text}
                    </button>
                  ) : (
                    f.text
                  )}
                </span>
              ))}
            </p>
          )}
        </div>
      )}
    </>
  )
}

/** The same places in the same heights: nothing below moves when the words arrive. */
const Waiting = ({ long }: { long: boolean }) => (
  <div role="status" aria-label="Loading" className="animate-appear sm:col-span-2">
    <div className="flex h-[35px] items-center gap-3.5 sm:h-9">
      <Skeleton className="size-3 rounded-full!" />
      <Skeleton className="h-5 w-72 max-w-[80%]" />
    </div>
    {long && (
      <>
        <div className="flex h-[35px] items-center pl-[26px] sm:hidden">
          <Skeleton className="h-5 w-40" />
        </div>
        <div className="mt-1.5 flex h-[22.75px] items-center pl-[26px]">
          <Skeleton className="h-3 w-44" />
        </div>
      </>
    )}
    <Skeleton className="mt-5 h-9 w-28 rounded-full! sm:hidden" />
  </div>
)
