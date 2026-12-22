import { closeSearchPanel, findNext, findPrevious, getSearchQuery, replaceAll, replaceNext, SearchQuery, setSearchQuery } from '@codemirror/search'
import { EditorView } from '@codemirror/view'
import { ArrowDown, ArrowUp, CaseSensitive, Regex, WholeWord, X } from 'lucide-react'
import { useState, type KeyboardEvent, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { SearchField } from '@/components/ui/SearchField'
import { Tooltip } from '@/components/ui/Tooltip'
import { cn } from '@/lib/cn'

/** More places than this are not counted. */
const MANY = 999

/** Searches one file, and replaces in it. It is drawn again with every change of the editor. */
export function FindBar({ view, readOnly }: { view: EditorView; readOnly: boolean }) {
  const query = getSearchQuery(view.state)
  const [replacing, setReplacing] = useState(false)
  // It searches from where the cursor was, so that a longer word stays at the same place.
  const [from] = useState(view.state.selection.main.from)
  const { count, at } = places(view, query)

  const change = (patch: Partial<ConstructorParameters<typeof SearchQuery>[0]>) => {
    const { search, replace, caseSensitive, regexp, wholeWord } = query
    const next = new SearchQuery({ search, replace, caseSensitive, regexp, wholeWord, literal: true, ...patch })
    const hit = next.valid ? (first(next, view, from) ?? first(next, view, 0)) : undefined
    view.dispatch({
      effects: hit ? [setSearchQuery.of(next), EditorView.scrollIntoView(hit.from, { y: 'center' })] : setSearchQuery.of(next),
      ...(hit && { selection: { anchor: hit.from, head: hit.to } }),
    })
  }
  const close = () => {
    closeSearchPanel(view)
    view.focus()
  }
  const onKeyDown = (enter: (e: KeyboardEvent) => void) => (e: KeyboardEvent) => {
    if (e.key === 'Escape') close()
    else if (e.key === 'Enter') enter(e)
    else return
    e.preventDefault()
    e.stopPropagation()
  }

  return (
    <div role="search" aria-label="This file" className="flex flex-wrap items-center gap-2 pr-5 pb-3 pl-5 font-sans sm:pl-[calc(var(--code-margin)+26px)]">
      <SearchField
        autoFocus
        label="Search this file"
        value={query.search}
        onFocus={(e) => e.target.select()}
        onChange={(search) => change({ search })}
        onKeyDown={onKeyDown((e) => void (e.shiftKey ? findPrevious : findNext)(view))}
        style={{ paddingRight: 160 }}
        className="flex-1 basis-60 sm:max-w-96"
        end={
          <span className="absolute inset-y-0 right-1.5 flex items-center gap-0.5">
            {query.search && (
              <span className="mr-1.5 text-caption text-fg-muted tabular-nums">{!query.valid || count === 0 ? 'None' : at ? `${at} of ${count > MANY ? `${MANY}+` : count}` : count > MANY ? `${MANY}+` : count}</span>
            )}
            <Option label="Match Case" on={query.caseSensitive} onPress={() => change({ caseSensitive: !query.caseSensitive })}>
              <CaseSensitive />
            </Option>
            <Option label="Whole Words" on={query.wholeWord} onPress={() => change({ wholeWord: !query.wholeWord })}>
              <WholeWord />
            </Option>
            <Option label="Regular Expression" on={query.regexp} onPress={() => change({ regexp: !query.regexp })}>
              <Regex />
            </Option>
          </span>
        }
      />
      <span className="flex">
        <IconButton label="Previous" disabled={count === 0} onClick={() => findPrevious(view)}>
          <ArrowUp className="size-4" />
        </IconButton>
        <IconButton label="Next" disabled={count === 0} onClick={() => findNext(view)}>
          <ArrowDown className="size-4" />
        </IconButton>
      </span>
      {!readOnly &&
        (replacing ? (
          <>
            <Input
              autoFocus
              aria-label="Replace with"
              value={query.replace}
              onChange={(e) => change({ replace: e.target.value })}
              onKeyDown={onKeyDown(() => void replaceNext(view))}
              spellCheck={false}
              className="min-w-0 flex-1 basis-40 sm:max-w-64"
              placeholder="Replace with"
            />
            <Button disabled={count === 0} onClick={() => replaceNext(view)}>
              Replace
            </Button>
            <Button disabled={count === 0} onClick={() => replaceAll(view)}>
              Replace All
            </Button>
          </>
        ) : (
          <Button variant="ghost" onClick={() => setReplacing(true)}>
            Replace
          </Button>
        ))}
      <IconButton label="Close" tooltip={false} className="ml-auto" onClick={close}>
        <X className="size-[18px]" />
      </IconButton>
    </div>
  )
}

function Option({ label, on, onPress, children }: { label: string; on: boolean; onPress: () => void; children: ReactNode }) {
  return (
    <Tooltip content={label}>
      <button
        type="button"
        aria-label={label}
        aria-pressed={on}
        onClick={onPress}
        className={cn('flex size-7 items-center justify-center rounded-xs transition-colors [&>svg]:size-4', on ? 'bg-surface-3 text-fg' : 'text-fg-subtle hover:text-fg')}
      >
        {children}
      </button>
    </Tooltip>
  )
}

function first(query: SearchQuery, view: EditorView, from: number): { from: number; to: number } | undefined {
  const next = query.getCursor(view.state, from).next()
  return next.done ? undefined : next.value
}

/** How many there are, and which of them is selected. */
function places(view: EditorView, query: SearchQuery): { count: number; at: number } {
  let count = 0
  let at = 0
  if (!query.search || !query.valid) return { count, at }
  const { from, to } = view.state.selection.main
  const cursor = query.getCursor(view.state)
  for (let next = cursor.next(); !next.done && count <= MANY; next = cursor.next()) {
    count++
    if (next.value.from === from && next.value.to === to) at = count
  }
  return { count, at }
}
