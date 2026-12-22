import { ArrowDown, ArrowUp, Columns2, Ellipsis, Pencil, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { cn } from '@/lib/cn'
import type { DashboardBlock } from '@/lib/types'
import { BlockDialog } from './BlockDialog'
import { Block } from './blocks'
import { moved, titleOf } from './dashboard'
import type { Dashboard } from './useDashboard'
import { useDrag } from './useDrag'
import type { View } from './view'

/**
 * What stands on Health, two by two. While it is edited each block has a menu, and is moved by hand:
 * with a mouse held anywhere, with a finger by its head, since the rest of it scrolls the page.
 * `fresh` is one that was just added.
 */
export function Board({ blocks, view, dashboard, editing, fresh }: { blocks: DashboardBlock[]; view: View; dashboard: Dashboard; editing: boolean; fresh: string | null }) {
  const [edited, setEdited] = useState<DashboardBlock>()
  const { change, remove } = dashboard
  const { grid, order, held, hold } = useDrag(
    blocks.map((b) => b.id),
    blocks.map((b) => (b.wide ? 'w' : '')).join(','),
    (ids) => change((now) => ids.flatMap((id) => now.find((b) => b.id === id) ?? [])),
  )
  useEffect(() => {
    const el = fresh && grid.current?.querySelector(`[data-block="${CSS.escape(fresh)}"]`)
    if (el) el.scrollIntoView({ block: 'center', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }, [fresh, grid])

  /** The menu goes with its block, so the one of the next takes the focus. */
  const drop = (b: DashboardBlock, i: number) => {
    const next = blocks[i + 1] ?? blocks[i - 1]
    const byKey = document.activeElement?.matches(':focus-visible')
    remove(b)
    setTimeout(() => {
      const heir = grid.current?.querySelector(next ? `[data-block="${CSS.escape(next.id)}"]` : '[data-block]')
      heir?.querySelector<HTMLElement>('[aria-haspopup=menu]')?.focus({ preventScroll: true, focusVisible: byKey })
    })
  }

  const menu = (b: DashboardBlock, i: number) => (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label={`${titleOf(b)}: more`} tooltip={false} size="sm" className="-my-1.5 -mr-2">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent>
        <MenuItem icon={<Pencil />} onSelect={() => setEdited(b)}>
          Edit…
        </MenuItem>
        <Width block={b} onChange={(wide) => change((now) => now.map((x) => (x.id === b.id ? { ...x, wide } : x)))} />
        <MenuItem icon={<ArrowUp />} disabled={i === 0} onSelect={() => change((now) => moved(now, b.id, i - 1))}>
          Move Up
        </MenuItem>
        <MenuItem icon={<ArrowDown />} disabled={i === blocks.length - 1} onSelect={() => change((now) => moved(now, b.id, i + 1))}>
          Move Down
        </MenuItem>
        <MenuSeparator />
        <MenuItem icon={<Trash2 />} danger onSelect={() => drop(b, i)}>
          Remove
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )

  return (
    <>
      <div ref={grid} className={cn('relative grid gap-3 md:grid-cols-2', held && 'cursor-grabbing select-none')}>
        {order.map((id, i) => {
          const b = blocks.find((x) => x.id === id)
          return (
            b && (
              <section
                key={id}
                data-block={id}
                aria-label={titleOf(b)}
                onPointerDown={editing ? (e) => (e.pointerType === 'mouse' || (e.target as Element).closest('header')) && hold(e, id) : undefined}
                className={cn(
                  'pane flex min-w-0 flex-col',
                  b.wide ? 'md:col-span-2' : hasLines(b) && 'md:max-lg:col-span-2',
                  editing && 'cursor-grab select-none active:cursor-grabbing',
                  id === fresh && 'animate-fade-in',
                  id === held && 'z-10 shadow-float',
                )}
              >
                <Block block={b} view={view} editing={editing} menu={editing && menu(b, i)} />
              </section>
            )
          )
        })}
      </div>
      <BlockDialog
        block={edited}
        services={[...view.names].map(([id, name]) => ({ id, name }))}
        onClose={() => setEdited(undefined)}
        onSave={(b) => {
          change((now) => now.map((x) => (x.id === b.id ? { ...b, wide: x.wide } : x)))
          setEdited(undefined)
        }}
      />
    </>
  )
}

/** Lines need the whole width of a tablet. */
const hasLines = (b: DashboardBlock) => b.kind === 'logs' || b.kind === 'http_logs'

/** Whether a block has a row to itself: nothing to choose where it has one anyway. */
function Width({ block, onChange }: { block: DashboardBlock; onChange: (wide: boolean) => void }) {
  const [two] = useState(() => window.matchMedia(`(min-width: ${hasLines(block) ? 64 : 48}rem)`).matches)
  return (
    two && (
      <MenuItem icon={<Columns2 />} onSelect={() => onChange(!block.wide)}>
        {block.wide ? 'Half Width' : 'Full Width'}
      </MenuItem>
    )
  )
}
