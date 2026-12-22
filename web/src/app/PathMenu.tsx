import * as RP from '@radix-ui/react-popover'
import { useRouter } from '@tanstack/react-router'
import { useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { StatusDot } from '@/components/ui/StatusDot'
import { MenuContent, MenuItem, menuRow, MenuRoot, MenuSeparator, menuSurface, MenuTrigger } from '@/components/ui/Menu'
import { MenuCheck, MenuLink } from '@/components/ui/MenuLink'
import { PopoverTrigger } from '@/components/ui/Popover'
import { searchRow } from '@/components/ui/SearchField'
import { rank } from '@/features/search/rank'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import type { Tone } from '@/lib/words'
import { PathChevron } from './Bar'
import { pathMenu, pathMenuEarlier } from './barStyles'
import { useChoices } from './useChoices'

export interface PathItem {
  id: string
  name: string
  /** Other words that find it. */
  words?: string
  icon?: ReactNode
  /** How it is, shown only when it is not well. */
  state?: { tone: Tone; label: string; busy?: boolean }
  /** Where it leads, or what it does. */
  href?: string
  newTab?: boolean
  onSelect?: () => void
}

/** More than this are not seen at a glance: then there is a field to find one in. */
const LONG = 8
/** A list of up to so many rows is shown whole; of a longer one, half a row says that there are more. */
const WHOLE = 10
const SHOWN = 8.5
const ROW = 36
const LINE = 9
/** The names in the menu stand under the name that opens it. */
const OUT = -6

interface Menu {
  /** What pressing the name does, read out: "Project: storefront. Switch project". */
  label: string
  /** What the field searches, read out: "Search projects". */
  find: string
  /** Groups of what is here; a line stands between them. */
  groups: PathItem[][]
  /** What is open: one of them, or one of each group. */
  current?: string | string[]
  /** What can be done to the list, under it. */
  actions?: PathItem[]
  /** Another name stands beside it: where there is little room, both give up what is not their name. */
  tight?: boolean
  /** Something in it is open, whose name comes after it. */
  quiet?: boolean
  /** The name that opens it. */
  children: ReactNode
}

/** What else is here, behind a name in the path. */
export function PathMenu(menu: Menu) {
  const groups = menu.groups.filter((g) => g.length > 0)
  return groups.flat().length > LONG ? <LongMenu {...menu} groups={groups} /> : <ShortMenu {...menu} groups={groups} />
}

/** Marks stand before the names only when most have one: of a column that is empty nearly all the way down nobody sees what it is for. */
const marked = (items: PathItem[]) => items.some((i) => i.icon) && items.filter((i) => i.icon).length * 2 >= items.length

const isOpen = (current: Menu['current'], id: string) => (Array.isArray(current) ? current.includes(id) : current === id)

const name = ({ tight, quiet }: Pick<Menu, 'tight' | 'quiet'>) =>
  cn(quiet ? pathMenuEarlier : pathMenu, tight && 'max-lg:px-1 max-sm:text-body max-lg:[&>svg:last-child]:hidden')

function ShortMenu({ label, groups, current, actions = [], tight, quiet, children }: Menu) {
  const icons = marked(groups.flat())
  return (
    <MenuRoot>
      <MenuTrigger aria-label={label} className={name({ tight, quiet })}>
        {children}
        <PathChevron />
      </MenuTrigger>
      <MenuContent align="start" alignOffset={OUT} className="min-w-56 sm:max-w-96">
        {[...groups, actions].map((group, i) => (
          <div key={i} role="presentation">
            {i > 0 && group.length > 0 && <MenuSeparator />}
            {group.map((item) => {
              const body = <Body item={item} icons={icons} current={isOpen(current, item.id)} />
              return item.href ? (
                <MenuLink key={item.id} href={item.href} newTab={item.newTab}>
                  {body}
                </MenuLink>
              ) : (
                <MenuItem key={item.id} onSelect={item.onSelect}>
                  {body}
                </MenuItem>
              )
            })}
          </div>
        ))}
      </MenuContent>
    </MenuRoot>
  )
}

function LongMenu({ label, tight, quiet, children, ...list }: Menu) {
  const [open, setOpen] = useState(false)
  const panel = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  return (
    <RP.Root open={open} onOpenChange={setOpen}>
      <PopoverTrigger ref={button} aria-label={label} className={name({ tight, quiet })}>
        {children}
        <PathChevron />
      </PopoverTrigger>
      <RP.Portal>
        <RP.Content
          ref={panel}
          aria-label={list.find}
          align="start"
          alignOffset={OUT}
          sideOffset={6}
          collisionPadding={8}
          onOpenAutoFocus={(e) => {
            // On a touch screen the keyboard would cover half of the list before anyone asked for it.
            if (window.matchMedia('(pointer: fine)').matches) return
            e.preventDefault()
            panel.current?.focus()
          }}
          className={cn(
            menuSurface,
            'w-80 origin-(--radix-popover-content-transform-origin) focus:outline-none data-[state=closed]:animate-menu-out data-[state=open]:animate-menu-in',
          )}
        >
          <Finder
            {...list}
            onLeave={() => {
              setOpen(false)
              // A dialog gives the focus back to what had it: the name, not a field that is gone.
              if (button.current) giveFocusBack(button.current)
            }}
          />
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  )
}

/** The field and the list. It is as high whatever is typed; while one types, only what fits is shown. */
function Finder({ find, groups, current, actions = [], onLeave }: Omit<Menu, 'label' | 'tight' | 'quiet' | 'children'> & { onLeave: () => void }) {
  const router = useRouter()
  const [query, setQuery] = useState('')
  const items = groups.flat()
  const typed = query.trim() !== ''
  const shown = typed ? rank(query, items) : items
  const all = typed ? shown : [...items, ...actions]
  const icons = marked(items)

  const choose = (item: PathItem, beside = false) => {
    if (!beside) onLeave()
    if (item.href && (beside || item.newTab)) window.open(item.href, '_blank', 'noopener')
    else if (item.href) void router.navigate({ href: item.href })
    else item.onSelect?.()
  }
  const { chosen, list, onKeyDown, point, reset } = useChoices(
    all.map((i) => i.id),
    (id, beside) => choose(all.find((i) => i.id === id)!, beside),
    { start: Array.isArray(current) ? current[0] : current },
  )
  const row = (item: PathItem) => {
    const Tag = item.href ? 'a' : 'div'
    return (
      <Tag
        key={item.id}
        id={`path-${item.id}`}
        role="option"
        aria-selected={item.id === chosen}
        data-chosen={item.id === chosen || undefined}
        href={item.href}
        tabIndex={-1}
        onPointerMove={point(item.id)}
        // The focus stays in the field.
        onMouseDown={(e: MouseEvent) => e.preventDefault()}
        onClick={(e: MouseEvent) => {
          e.preventDefault()
          choose(item, e.metaKey || e.ctrlKey)
        }}
        className={cn(menuRow, item.id === chosen && 'bg-surface-3')}
      >
        <Body item={item} icons={icons} current={isOpen(current, item.id)} />
      </Tag>
    )
  }
  const height = items.length > WHOLE ? SHOWN * ROW : items.length * ROW + (groups.length - 1) * LINE
  const foot = actions.length > 0 ? actions.length * ROW + LINE : 0
  return (
    <>
      <input
        role="combobox"
        aria-label={find}
        aria-expanded
        aria-controls="path-list"
        aria-autocomplete="list"
        aria-activedescendant={chosen && `path-${chosen}`}
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        placeholder="Search"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value)
          reset()
        }}
        onKeyDown={onKeyDown}
        className={cn(searchRow, '-mx-1.5 -mt-1.5 mb-1.5 w-[calc(100%+12px)]!')}
      />
      <div ref={list} id="path-list" role="listbox" aria-label={find}>
        <div style={{ height: height + (typed ? foot : 0) }} className="max-h-[calc(var(--radix-popover-content-available-height)-8rem)] overflow-y-auto overscroll-contain">
          {typed
            ? shown.map(row)
            : groups.map((group, i) => (
                <div key={i} role="presentation">
                  {i > 0 && <MenuLine />}
                  {group.map(row)}
                </div>
              ))}
          {typed && shown.length === 0 && (
            <p role="status" className="px-2.5 py-2 text-body text-fg-muted">
              Nothing found
            </p>
          )}
        </div>
        {!typed && actions.length > 0 && (
          <>
            <MenuLine />
            {actions.map(row)}
          </>
        )}
      </div>
    </>
  )
}

const MenuLine = () => <div role="separator" className="mx-2 my-1 h-px bg-border" />

/** Names stand in one line, whether or not every one of them has a mark. */
function Body({ item, icons, current }: { item: PathItem; icons: boolean; current: boolean }) {
  const trouble = item.state && (item.state.tone === 'danger' || item.state.tone === 'warning') ? item.state : undefined
  return (
    <>
      {icons && <span className="flex size-4 shrink-0 items-center justify-center text-fg-muted [&>svg]:size-4">{item.icon}</span>}
      <span className="min-w-0 flex-1 truncate">{item.name}</span>
      {trouble && (
        <>
          <StatusDot info={{ ...trouble, busy: !!trouble.busy }} />
          <span className="sr-only">{trouble.label}</span>
        </>
      )}
      {current && <MenuCheck />}
    </>
  )
}
