import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Mark } from '@/app/Logo'
import { usePageTitle } from '@/app/usePageTitle'
import { cn } from '@/lib/cn'
import { useDoor } from './door'

/** Whether the page before had the mark too: then it stays where it is, and only the words under it change. */
let markStands = false

/**
 * A page of the entrance: a few words and what they ask for, in the middle of the picture (door.ts).
 * Without a title there is only the picture: something is still being read.
 */
export function AuthLayout({ title, line, children }: { title?: string; line?: ReactNode; children?: ReactNode }) {
  const content = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const [stays] = useState(() => markStands)
  useDoor(content)
  usePageTitle(title)
  useEffect(() => {
    markStands = !!title
    return () => {
      markStands = false
    }
  }, [title])
  useEffect(() => {
    // Where nothing asks for the keyboard, a screen reader starts at the title of the new page.
    if (title && !content.current?.contains(document.activeElement)) heading.current?.focus({ preventScroll: true })
  }, [title])
  return (
    // Hung by its top, not by its middle: the mark and the title stand at the same place on every page,
    // and an error that adds a line moves only what is under it.
    <main className="flex flex-col items-center px-6 pt-[max(1.5rem,calc(50dvh-190px))] pb-12">
      <div ref={content} className="w-full max-w-[340px]">
        {title ? (
          <>
            <Mark className={cn('mx-auto size-9 text-fg', !stays && 'animate-rise')} />
            <div key={title} className="mt-6 animate-rise">
              <h1
                ref={heading}
                tabIndex={-1}
                className={cn(
                  'text-center text-heading leading-[1.12] font-semibold tracking-[-0.025em] text-balance outline-none [overflow-wrap:anywhere] sm:-mx-12',
                  title.length <= 24 && 'sm:text-display',
                )}
              >
                {title}
              </h1>
              {line && <p className="mt-3 text-center text-lead leading-relaxed text-balance text-fg-muted [overflow-wrap:anywhere]">{line}</p>}
              {children && <div className="mt-8">{children}</div>}
            </div>
          </>
        ) : (
          <Waiting />
        )}
      </div>
    </main>
  )
}

/** The picture alone for a moment; then the mark opens and closes its road, as wherever something is waited for. */
function Waiting() {
  const [long, setLong] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setLong(true), 900)
    return () => clearTimeout(t)
  }, [])
  return long ? (
    <div role="status" aria-label="Loading" className="animate-fade-in">
      <Mark animated="loop" className="mx-auto size-10 text-fg-subtle" />
    </div>
  ) : null
}

/** An email address: whole on its line, and broken at its @ only where it is longer than one. */
export function EmailAddress({ children }: { children: string }) {
  const at = children.lastIndexOf('@') + 1
  return (
    <span className="inline-block max-w-full">
      {children.slice(0, at)}
      <wbr />
      {children.slice(at)}
    </span>
  )
}

/** What else can be done here, in words under the form. */
export function QuietButton({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="rounded-xs px-1.5 py-1 text-body text-fg-muted transition-colors hover:text-fg">
      {children}
    </button>
  )
}
