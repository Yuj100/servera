import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Mark } from '@/app/Logo'
import { usePageTitle } from '@/app/usePageTitle'
import { cn } from '@/lib/cn'
import { useDoor } from './door'

/** What the page before left: whether the mark stood on it, and since when it moved. It stays where it is, and goes on. */
const before = { stands: false, moves: 0 }

/** Where the road is open in the loader's cycle (index.css, mark-loop), in ms: as it stood, so it begins to move. */
const OPEN = 1104

/**
 * A page of the entrance: a few words and what they ask for. Without a title something is still being read:
 * there is only a mark that stood there before; when it takes long the mark closes and opens its road, as
 * wherever something is waited for. `picture` stands behind the first pages of an installation (door.ts).
 */
export function AuthLayout({ title, line, picture = false, children }: { title?: string; line?: ReactNode; picture?: boolean; children?: ReactNode }) {
  const content = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const [stands, setStands] = useState(before.stands)
  const [moves, setMoves] = useState(before.moves)
  const [ahead] = useState(() => OPEN + (moves && performance.now() - moves))
  useDoor(content, picture)
  usePageTitle(title)
  useEffect(() => {
    if (!title && moves) return
    const t = title
      ? setTimeout(() => {
          setStands(true)
          setMoves(0)
        }, 300)
      : setTimeout(() => setMoves(performance.now()), 900)
    return () => clearTimeout(t)
  }, [title, moves])
  useEffect(() => {
    before.stands = !!title || stands || !!moves
    before.moves = title ? 0 : moves
    return () => {
      before.stands = false
      before.moves = 0
    }
  }, [title, stands, moves])
  useEffect(() => {
    // Where nothing asks for the keyboard, a screen reader starts at the title of the new page.
    if (title && !content.current?.contains(document.activeElement)) heading.current?.focus({ preventScroll: true })
  }, [title])
  return (
    // Hung by its top, not by its middle: the mark and the title stand at the same place on every page,
    // and an error that adds a line moves only what is under it.
    <main className="flex flex-col items-center px-6 pt-[max(1.5rem,calc(50dvh-190px))] pb-12">
      <div ref={content} className="w-full max-w-[360px]">
        {(title || stands || moves > 0) && (
          <Mark
            animated={moves ? (title ? 'looped' : 'loop') : undefined}
            className={cn('mx-auto size-9 text-fg [&_.mark-cover-loop]:[animation-delay:var(--ahead)]!', !stands && (moves ? 'animate-fade-in' : 'animate-rise'))}
            style={{ '--ahead': `${-ahead}ms` } as CSSProperties}
          />
        )}
        {!title && moves > 0 && (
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
export function QuietButton({ children, busy, onClick }: { children: ReactNode; /** It is under way. */ busy?: boolean; onClick: () => void }) {
  return (
    <button type="button" aria-busy={busy || undefined} onClick={onClick} className="rounded-xs px-1.5 py-1 text-body text-fg-muted transition-colors hover:text-fg aria-busy:opacity-60">
      {children}
    </button>
  )
}
