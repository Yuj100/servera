import { Link } from '@tanstack/react-router'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Skeleton } from '@/components/ui/Skeleton'
import { cn } from '@/lib/cn'
import { useMediaQuery } from '@/lib/mediaQuery'
import type { RedisKey } from '@/lib/types'
import { useNarrow } from './place'
import { bytesWord, keyAddress, timeLeft, typeWord } from './redisKeys'

const AHEAD = 12

/** The keys that were found, by name: what each is, and how long it stays. More are read near the end. */
export function KeyList({ projectId, keys, open, more, onMore }: { projectId: string; keys: RedisKey[]; open: string | undefined; more: boolean; onMore: () => void }) {
  const box = useRef<HTMLElement>(null)
  const narrow = useNarrow()
  const touch = useMediaQuery('(hover: none)')
  const height = touch ? 44 : 36
  const [seen, setSeen] = useState({ from: 0, to: 40 })
  const first = useRef<{ hex: string; at: number }>(undefined)

  const measure = useCallback(() => {
    const el = box.current
    if (!el) return
    const at = Math.floor(el.scrollTop / height)
    const from = Math.max(0, at - AHEAD)
    const to = Math.ceil((el.scrollTop + el.clientHeight) / height) + AHEAD
    first.current = keys[at] && { hex: keys[at].hex, at }
    setSeen((s) => (s.from === from && s.to === to ? s : { from, to }))
    if (more && to >= keys.length) onMore()
  }, [height, keys, more, onMore])

  // Names that arrive take their place in the order; what is being read stays where it is.
  useLayoutEffect(() => {
    const el = box.current
    const was = first.current
    if (el && was && el.scrollTop > 0) {
      const now = keys.findIndex((k) => k.hex === was.hex)
      if (now >= 0 && now !== was.at) el.scrollTop += (now - was.at) * height
    }
    measure()
  }, [keys, height, measure])

  useEffect(() => {
    const el = box.current
    if (!el) return
    const watch = new ResizeObserver(measure)
    watch.observe(el)
    return () => watch.disconnect()
  }, [measure])

  return (
    <nav
      ref={box}
      aria-label="Keys"
      onScroll={measure}
      onKeyDown={(e) => {
        const by = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
        const row = (e.target as HTMLElement).closest<HTMLElement>('[data-key]')
        if (!by || !row) return
        e.preventDefault()
        // On a wide window the value follows the arrows.
        const next = box.current?.querySelector<HTMLElement>(`[data-key="${Number(row.dataset.key) + by}"]`)
        next?.focus()
        if (!narrow) next?.click()
      }}
      className="min-h-0 flex-1 overflow-y-auto overscroll-contain pr-3 pl-5"
    >
      <div className="relative" style={{ height: keys.length * height }}>
        {keys.slice(seen.from, seen.to).map((k, n) => {
          const i = seen.from + n
          const address = keyAddress(k)
          const left = timeLeft(k.ttl)
          return (
            <Link
              key={k.hex}
              data-key={i}
              to="/projects/$projectId"
              params={{ projectId }}
              search={(prev) => ({ ...prev, section: undefined, open: address })}
              replace={!narrow}
              draggable={false}
              title={k.key.text}
              aria-current={address === open ? 'page' : undefined}
              className={cn('absolute inset-x-0 flex items-center gap-3 rounded-full px-3.5 text-caption transition-colors', address === open ? 'bg-surface-2' : 'hover:bg-surface-2/60')}
              style={{ top: i * height, height: height - 1 }}
            >
              <KeyName k={k} />
              {left && <span className="shrink-0 text-micro text-fg-subtle tabular-nums">{left}</span>}
              <span className="w-[62px] shrink-0 text-right text-micro text-fg-subtle">{typeWord(k.type)}</span>
            </Link>
          )
        })}
      </div>
      {more && (
        <div role="status" aria-label="Loading">
          {['w-40', 'w-28', 'w-36'].map((w) => (
            <span key={w} className="flex items-center px-3.5" style={{ height }}>
              <Skeleton className={cn('h-2.5', w)} />
            </span>
          ))}
        </div>
      )}
      <div className="h-(--foot)" />
    </nav>
  )
}

/** From so many letters on the end of a name is an id, and the beginning says more. */
const LONG_END = 14

/** A long name keeps its end when that is short: it is where user:1 and user:2 differ. */
function KeyName({ k }: { k: RedisKey }) {
  const text = k.key.text
  if (text === undefined) return <span className="min-w-0 flex-1 truncate text-micro text-fg-subtle italic">{bytesWord(k.key)}</span>
  const cut = text.lastIndexOf(':', text.length - 2) + 1
  const start = cut > 0 && <span className={cn('text-fg-muted', text.length - cut <= LONG_END && 'min-w-[2ch] truncate')}>{text.slice(0, cut)}</span>
  return text.length - cut <= LONG_END ? (
    <span className="flex min-w-0 flex-1 font-mono whitespace-pre">
      {start}
      <span className="shrink-0">{text.slice(cut)}</span>
    </span>
  ) : (
    <span className="min-w-0 flex-1 truncate font-mono whitespace-pre">
      {start}
      {text.slice(cut)}
    </span>
  )
}
