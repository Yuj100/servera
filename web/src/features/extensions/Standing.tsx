import * as RT from '@radix-ui/react-tooltip'
import { Info, TriangleAlert } from 'lucide-react'
import { useRef, useState } from 'react'
import { cn } from '@/lib/cn'
import type { ExtensionStanding } from '@/lib/extensions'

/** One in development has no address that it is from. */
const standingWord = ({ reviewed, from }: ExtensionStanding) => (reviewed ? 'Reviewed by Servera' : from ? 'Not reviewed' : 'In development')

/** The blue seal, or the amber sign: whether Servera has read the code of this version. */
export function StandingMark({ reviewed, label, className = 'size-[22px]' }: { reviewed: boolean; /** Where no word beside it says the same. */ label?: boolean; className?: string }) {
  const named = label ? { role: 'img', 'aria-label': reviewed ? 'Reviewed by Servera' : 'Not reviewed' } : { 'aria-hidden': true }
  if (!reviewed) return <TriangleAlert className={cn('shrink-0 text-warning', className)} {...named} />
  return (
    <svg viewBox="0 0 24 24" className={cn('shrink-0 text-change', className)} {...named}>
      <path
        d="M3.85 8.62a4 4 0 0 1 4.78-4.77 4 4 0 0 1 6.74 0 4 4 0 0 1 4.78 4.78 4 4 0 0 1 0 6.74 4 4 0 0 1-4.77 4.78 4 4 0 0 1-6.75 0 4 4 0 0 1-4.78-4.77 4 4 0 0 1 0-6.76Z"
        fill="currentColor"
        stroke="currentColor"
        strokeWidth="1.5"
      />
      <path d="m8.5 12.2 2.4 2.3 4.6-4.7" fill="none" stroke="#fff" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

/**
 * Whether Servera has read an extension's code, under its name (ADR 0129). What that means stands in a
 * tooltip: for a mouse that rests on it, for the keyboard's focus and for a finger's tap.
 */
export function Standing({ standing: { reviewed, from }, className }: { standing: ExtensionStanding; className?: string }) {
  const [open, setOpen] = useState(false)
  const words = useRef<HTMLButtonElement>(null)
  return (
    <RT.Root open={open} onOpenChange={setOpen} delayDuration={100}>
      <RT.Trigger
        ref={words}
        // A tooltip closes when it is pressed. A finger has no other way to open this one.
        onPointerDown={(e) => e.preventDefault()}
        onClick={(e) => {
          e.preventDefault()
          setOpen(true)
        }}
        className={cn('-mx-1 inline-flex min-h-8 items-center gap-2 rounded-full px-1 text-body font-medium', !reviewed && 'text-warning', className)}
      >
        <StandingMark reviewed={reviewed} className={reviewed ? 'size-[22px]' : 'size-5'} />
        {standingWord({ reviewed, from })}
        <Info className={cn('size-4', reviewed ? 'text-fg-subtle' : 'opacity-70')} aria-hidden />
      </RT.Trigger>
      <RT.Portal>
        <RT.Content
          side="bottom"
          align="start"
          sideOffset={8}
          collisionPadding={12}
          // Escape closes this, and does not also lead back from the page.
          onEscapeKeyDown={(e) => e.stopPropagation()}
          onPointerDownOutside={(e) => words.current?.contains(e.target as Node) && e.preventDefault()}
          className="over z-[100] w-72 max-w-[calc(100vw-1.5rem)] origin-(--radix-tooltip-content-transform-origin) rounded-card bg-surface px-4 py-3.5 text-caption leading-relaxed text-fg shadow-float data-[state=closed]:animate-menu-out data-[state=delayed-open]:animate-menu-in data-[state=instant-open]:animate-menu-in"
        >
          {reviewed ? (
            'We read the code of this version. A new version is reviewed again before you are offered it.'
          ) : !from ? (
            "It runs on somebody's computer, and nobody at Servera has read its code."
          ) : (
            <>
              Nobody at Servera has read this code. Install it only if you trust who made it: <span className="font-medium wrap-anywhere">{from}</span>
            </>
          )}
        </RT.Content>
      </RT.Portal>
    </RT.Root>
  )
}
