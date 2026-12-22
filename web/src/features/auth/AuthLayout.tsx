import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Mark } from '@/app/Logo'
import { usePageTitle } from '@/app/usePageTitle'
import { cn } from '@/lib/cn'
import { useDoor } from './door'

/** Whether the page before had the mark too: then it stays where it is, and only the words under it change. */
let markStands = false

/**
 * A page of the entrance: a few words and what they ask for, in the middle of the picture (door.ts).
 * Without a title something is still being read: there is only the picture, and a mark that stood there;
 * when it takes long the mark closes and opens its road, as wherever something is waited for.
 */
export function AuthLayout({ title, line, children }: { title?: string; line?: ReactNode; children?: ReactNode }) {
  const content = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const [stands, setStands] = useState(() => markStands)
  const [long, setLong] = useState(false)
  const waits = !title && long
  useDoor(content)
  usePageTitle(title)
  useEffect(() => {
    const t = title
      ? setTimeout(() => {
          setStands(true)
          setLong(false)
        }, 300)
      : setTimeout(() => setLong(true), 900)
    return () => clearTimeout(t)
  }, [title])
  useEffect(() => {
    markStands = !!title || stands || long
    return () => {
      markStands = false
    }
  }, [title, stands, long])
  useEffect(() => {
    // Where nothing asks for the keyboard, a screen reader starts at the title of the new page.
    if (title && !content.current?.contains(document.activeElement)) heading.current?.focus({ preventScroll: true })
  }, [title])
  return (
    // Hung by its top, not by its middle: the mark and the title stand at the same place on every page,
    // and an error that adds a line moves only what is under it.
    <main className="flex flex-col items-center px-6 pt-[max(1.5rem,calc(50dvh-190px))] pb-12">
      <div ref={content} className="w-full max-w-[360px]">
        {(title || stands || long) && (
          <Mark
            key={waits ? 'waits' : 'stands'}
            animated={waits ? 'loop' : undefined}
            // Waiting begins with the road open, as it stood.
            className={cn('mx-auto size-9 text-fg [&_.mark-cover-loop]:[animation-delay:-1104ms]', !stands && (waits ? 'animate-fade-in' : !long && 'animate-rise'))}
          />
        )}
        {waits && (
          <p role="status" className="sr-only">
            Loading
          </p>
        )}
        {title && (
          <div key={title} className="mt-6 animate-rise">
            <h1
              ref={heading}
              tabIndex={-1}
              className={cn(
                'text-center text-heading leading-[1.12] font-semibold tracking-[-0.025em] text-balance outline-none [overflow-wrap:anywhere] sm:-mx-12',
                title.length <= 24 && 'sm:text-display sm:tracking-[-0.03em]',
              )}
            >
              {title}
            </h1>
            {line && <p className="mt-3 text-center text-lead leading-relaxed text-balance text-fg-muted [overflow-wrap:anywhere]">{line}</p>}
            {children && <div className="mt-8">{children}</div>}
          </div>
        )}
      </div>
    </main>
  )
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
