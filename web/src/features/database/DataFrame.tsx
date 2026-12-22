import { ChevronLeft, RotateCw } from 'lucide-react'
import { createContext, useContext, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { IconButton } from '@/components/ui/IconButton'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import { useNarrow } from './place'

const Places = createContext<{ line: HTMLElement | null; over: HTMLElement | null }>({ line: null, over: null })

/**
 * The Data place: one line, and under it the whole window. The line begins with the views; what is
 * open in one puts its own controls after them (TopLine), and what comes closer lies over all of it
 * (Over). The `bar` stands over that too.
 */
export function DataFrame({ views, bar, children }: { views: ReactNode; bar?: ReactNode; children: ReactNode }) {
  const [line, setLine] = useState<HTMLElement | null>(null)
  const [over, setOver] = useState<HTMLElement | null>(null)
  return (
    <div className="relative flex h-full min-h-0 flex-col">
      <div className="group/line flex h-15 shrink-0 items-center gap-4 px-5">
        <div className="shrink-0 group-has-data-instead/line:hidden">{views}</div>
        <div ref={setLine} className="flex min-w-0 flex-1 items-center gap-1" />
      </div>
      <Places.Provider value={{ line, over }}>
        <div className="relative min-h-0 flex-1">{children}</div>
      </Places.Provider>
      <div ref={setOver} />
      {bar}
    </div>
  )
}

/** Controls in the line above, beside the views. */
export function TopLine({ children }: { children: ReactNode }) {
  const { line } = useContext(Places)
  return line && createPortal(children, line)
}

/** What opened out of the page and covers it: a row, a document. */
export function Over({ children }: { children: ReactNode }) {
  const { over } = useContext(Places)
  return over && createPortal(<Front>{children}</Front>, over)
}

/** The keyboard comes along, and nothing underneath can be reached until it goes. */
function Front({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const [from] = useState(() => document.activeElement)
  useLayoutEffect(() => {
    const el = box.current
    const under: HTMLElement[] = []
    for (let s = el?.parentElement?.previousElementSibling; s; s = s.previousElementSibling) if (s instanceof HTMLElement) under.push(s)
    for (const s of under) s.inert = true
    if (!el?.contains(document.activeElement)) el?.focus({ preventScroll: true })
    return () => {
      for (const s of under) s.inert = false
      // A question that closed it leaves the keyboard nowhere.
      setTimeout(() => {
        if (document.activeElement === document.body && from instanceof HTMLElement && from.isConnected) giveFocusBack(from)
      })
    }
  }, [from])
  return (
    <div ref={box} tabIndex={-1} className="outline-none">
      {children}
    </div>
  )
}

/** On a phone, the way back to the list and the name of what is open, in place of the views. */
export function BackLine({ label, name, onBack }: { label: string; name: string; onBack: () => void }) {
  return (
    <span data-instead className="flex min-w-0 items-center gap-1">
      <IconButton label={label} className="-ml-2.5" tooltip={false} onClick={onBack}>
        <ChevronLeft className="size-5" />
      </IconButton>
      <h2 className="truncate text-subtitle font-semibold">{name}</h2>
    </span>
  )
}

/** Reads it all again. The arrow turns while it does. */
export function Reload({ busy, onReload }: { busy: boolean; onReload: () => void }) {
  return (
    <IconButton label="Reload" onClick={onReload}>
      <RotateCw className={cn('size-4', busy && 'animate-spin')} />
    </IconButton>
  )
}

/** The names on the left, what is open on the right; on a phone one of the two. */
export function Split({ list, wide, children }: { list: ReactNode; /** A list with more to say than a name. */ wide?: boolean; children?: ReactNode }) {
  const narrow = useNarrow()
  return (
    <div className="flex h-full min-h-0">
      {(!narrow || !children) && <div className={cn('h-full w-full shrink-0', wide ? 'md:w-[360px]' : 'md:w-[232px]')}>{list}</div>}
      {children && (
        <div data-pane className="relative h-full min-w-0 flex-1 outline-none">
          {children}
        </div>
      )}
    </div>
  )
}
