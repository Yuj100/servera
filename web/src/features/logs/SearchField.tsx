import { Search, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Spinner } from '@/components/ui/Spinner'
import { cn } from '@/lib/cn'
import { isTypingTarget, overlayOpen } from '@/lib/platform'
import { readable, type Suggestion, suggestions, taken, type Vocabulary } from './query'

/** How long after the last key a search runs by itself. */
const PAUSE = 350

/** Something has taken longer than a blink. */
function useSlow(busy: boolean): boolean {
  const [slow, setSlow] = useState(false)
  useEffect(() => {
    if (!busy) return
    const t = setTimeout(() => setSlow(true), 250)
    return () => {
      clearTimeout(t)
      setSlow(false)
    }
  }, [busy])
  return busy && slow
}

/**
 * The search over the lines (docs/guides/logs.md). It searches as one types, once the last word can
 * be read; with a vocabulary it suggests tags, fields and their values. / leads to it from anywhere.
 */
export function SearchField({
  value,
  onSearch,
  placeholder,
  vocabulary,
  busy = false,
  className,
}: {
  value: string
  onSearch: (q: string) => void
  placeholder: string
  vocabulary?: Vocabulary
  /** The answer is taking a moment. */
  busy?: boolean
  className?: string
}) {
  const [text, setText] = useState(value)
  const [asked, setAsked] = useState(value)
  // A search set elsewhere, by going back or from a line's field, is written here.
  if (asked !== value) {
    setAsked(value)
    if (text.trim() !== value) setText(value)
  }
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const slow = useSlow(busy)

  const search = (q: string) => {
    clearTimeout(timer.current)
    if (q.trim() !== value) onSearch(q.trim())
  }
  useEffect(() => () => clearTimeout(timer.current), [])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target) || overlayOpen()) return
      if (!input.current?.offsetParent) return
      e.preventDefault()
      input.current.focus()
      input.current.select()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const offers = useMemo(() => (open && vocabulary ? suggestions(text, vocabulary) : []), [open, text, vocabulary])
  // While a tag is written the first offer is meant; a plain word means itself.
  const first = /(^|\s)-?@[^\s]*$/.test(text) ? 0 : -1
  const at = Math.min(active < 0 ? first : active, offers.length - 1)
  const write = (next: string) => {
    setText(next)
    setActive(-1)
    setOpen(true)
    clearTimeout(timer.current)
    if (readable(next, vocabulary)) timer.current = setTimeout(() => search(next), PAUSE)
  }
  const take = (s: Suggestion) => {
    const next = taken(text, s)
    setText(next)
    setActive(-1)
    if (s.whole) {
      search(next)
      setOpen(false)
    }
    input.current?.focus()
  }

  return (
    <div className={cn('relative min-w-0', className)}>
      <form
        role="search"
        onSubmit={(e) => {
          e.preventDefault()
          setOpen(false)
          search(text)
        }}
        className="flex h-9 items-center gap-2.5 rounded-full bg-[var(--field)] pr-1 pl-3.5 transition-[box-shadow,background-color] focus-within:bg-bg focus-within:shadow-[inset_0_0_0_1.5px_var(--fg)]"
      >
        <span aria-hidden className="relative size-4 shrink-0 text-fg-subtle">
          {slow ? <Spinner /> : <Search className="size-4" />}
        </span>
        <input
          ref={input}
          value={text}
          onChange={(e) => write(e.target.value)}
          onFocus={() => setOpen(true)}
          onClick={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              // One step at a time: the offers, the search, the field.
              if (offers.length) setOpen(false)
              else if (text) {
                setText('')
                search('')
              } else input.current?.blur()
              e.stopPropagation()
              e.preventDefault()
              return
            }
            if (!offers.length) return
            const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
            if (step) {
              e.preventDefault()
              const next = at < 0 ? (step > 0 ? 0 : offers.length - 1) : (at + step + offers.length) % offers.length
              setActive(next)
              list.current?.children[next]?.scrollIntoView({ block: 'nearest' })
            } else if ((e.key === 'Tab' && !e.shiftKey && at >= 0) || (e.key === 'Enter' && at >= 0)) {
              e.preventDefault()
              take(offers[at])
            }
          }}
          placeholder={placeholder}
          aria-label={placeholder}
          role={vocabulary ? 'combobox' : undefined}
          aria-expanded={vocabulary ? offers.length > 0 : undefined}
          aria-controls={offers.length ? 'log-search-offers' : undefined}
          aria-activedescendant={offers.length && at >= 0 ? `log-search-offer-${at}` : undefined}
          aria-autocomplete={vocabulary ? 'list' : undefined}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="search"
          className="h-full min-w-0 flex-1 bg-transparent font-mono text-caption outline-none placeholder:font-sans placeholder:text-body placeholder:text-fg-subtle"
        />
        {text && (
          <button
            type="button"
            aria-label="Clear Search"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setText('')
              search('')
              input.current?.focus()
              // All lines are what was asked for, not offers over them.
              setOpen(false)
            }}
            className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-surface-3 hover:text-fg"
          >
            <X className="size-4" />
          </button>
        )}
      </form>
      {offers.length > 0 && (
        <div
          ref={list}
          id="log-search-offers"
          role="listbox"
          // A list that scrolls would be a stop of its own, and the focus gone with it.
          tabIndex={-1}
          aria-label="Suggestions"
          // Pressing an offer must not take the focus from the field.
          onMouseDown={(e) => e.preventDefault()}
          className="absolute top-full left-0 z-30 mt-2 max-h-80 w-72 max-w-full origin-top-left overflow-y-auto overscroll-contain rounded-menu bg-material p-1.5 shadow-float backdrop-blur-xl backdrop-saturate-150 animate-menu-in"
        >
          {offers.map((s, i) => (
            <div
              key={s.text}
              id={`log-search-offer-${i}`}
              role="option"
              aria-selected={i === at}
              onMouseMove={() => i !== at && setActive(i)}
              onClick={() => take(s)}
              className={cn('flex h-9 cursor-default items-center rounded-control px-2.5 font-mono text-caption', i === at && 'bg-surface-3')}
            >
              <span className="truncate">{s.text}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
