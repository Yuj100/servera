import { ArrowUpRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

/** A way out of the dashboard that looks like the buttons beside it. */
export function LinkButton({ href, primary, children }: { href: string; primary?: boolean; children: ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer noopener"
      className={cn(
        'touch inline-flex h-9 shrink-0 items-center gap-1.5 rounded-full px-4 text-body font-medium whitespace-nowrap transition-[background-color,scale] active:scale-[0.98]',
        primary ? 'bg-accent text-accent-fg hover:bg-accent-hover' : 'bg-surface-2 hover:bg-surface-3',
      )}
    >
      {children}
      <ArrowUpRight className={cn('size-4', primary ? 'opacity-70' : 'text-fg-muted')} />
    </a>
  )
}
