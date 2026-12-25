import { Ellipsis, Plus } from 'lucide-react'
import { useCallback, useState, type ReactNode } from 'react'
import { ActionRow, Dot, EmptyRow, Group, Groups, Row, ShowMore } from '@/components/Pane'
import { StateLine } from '@/components/StateLine'
import { Button } from '@/components/ui/Button'
import { CopyButton } from '@/components/ui/CopyButton'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { Spinner } from '@/components/ui/Spinner'
import { TimeChart } from '@/features/observability/TimeChart'
import { cn } from '@/lib/cn'
import { useDialog } from '@/lib/dialog'
import type { Extension, ViewButton, ViewValue } from '@/lib/extensions'
import { absoluteTime, relativeTime } from '@/lib/format'
import { useNow } from '@/lib/useNow'
import type { Presses, Said as Words } from '../usePresses'
import { PressDialog } from './PressDialog'
import { asks, type Block, type Row as RowOf, type Screen } from './screen'
import { wayLink } from './ways'

/** A list shows this many rows, and the rest when it is asked for. */
const ROWS = 10

interface Shared {
  extension: Extension
  presses: Presses
  /** Presses a button, or opens what it asks first. `row` is what it is about. */
  onPress: (b: ViewButton, row?: string) => void
}

/**
 * A page of an extension (ADR 0129). It is data: the extension says what it means, and everything about
 * how that looks is here.
 */
export function ScreenView({ screen, extension, presses }: { screen: Screen; extension: Extension; presses: Presses }) {
  const dialog = useDialog<{ button: ViewButton; row?: string }>()
  const { show } = dialog
  const onPress = useCallback((button: ViewButton, row?: string) => (asks(button) ? show({ button, row }) : void presses.press(button)), [show, presses])
  const shared = { extension, presses, onPress }
  return (
    <>
      <Head screen={screen} {...shared} />
      <Groups>
        {screen.blocks.map((b) => (
          <BlockView key={b.id} block={b} {...shared} />
        ))}
      </Groups>
      {dialog.item && <PressDialog key={dialog.key} {...dialog.item} extension={extension} presses={presses} open={dialog.open} onClose={dialog.close} />}
    </>
  )
}

/** How it is in large words, and what can be done with all of it. The first page is named above it. */
function Head({ screen, extension, presses, onPress }: { screen: Screen } & Shared) {
  const { state, main, second, menu, under } = screen
  // On its first page the state speaks; on another the title does, and the state stands beside it.
  const words = under ? screen.title : state?.text || (state && extension.label)
  const aside = (under ? [state?.text, state?.note] : [state?.note]).filter(Boolean).join(' · ')
  // On a phone the buttons go below the words; a menu alone stays beside them, and only what it says goes below.
  const alone = !main && !second
  const buttons = (!alone || menu.length > 0) && (
    <div className={cn('flex flex-col items-end gap-2.5 sm:max-w-1/2 sm:shrink-0 max-sm:items-start', !words && 'ml-auto max-sm:ml-0', alone ? 'max-sm:contents' : state && 'max-sm:ml-6.5')}>
      <span className={cn('flex flex-wrap items-center gap-2 sm:justify-end', alone && 'max-sm:col-start-2', under && state && '-mt-1')}>
        {menu.length > 0 && (
          <MenuRoot>
            <MenuTrigger asChild>
              <IconButton label="More" tooltip={false} className="max-sm:order-last">
                {menu.some(presses.busy) ? <Spinner className="size-4" /> : <Ellipsis className="size-5" />}
              </IconButton>
            </MenuTrigger>
            <MenuContent align="end">{menuItems(menu, { extension, presses, onPress })}</MenuContent>
          </MenuRoot>
        )}
        {second && <HeadButton button={second} {...{ extension, presses, onPress }} />}
        {main && <HeadButton button={main} main {...{ extension, presses, onPress }} />}
      </span>
      <Said presses={presses} className={cn('sm:max-w-72 sm:text-right', alone && 'max-sm:col-span-2')} />
    </div>
  )
  if (!words && !buttons) return null
  return (
    <div className={cn('mb-8 flex items-start justify-between gap-6', alone ? 'max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:gap-3' : 'max-sm:flex-col max-sm:gap-5')}>
      {words && state ? (
        <StateLine as="h2" tone={state.tone} busy={state.busy} aside={aside || undefined} className={under ? 'text-title!' : undefined}>
          <span className="wrap-anywhere">{words}</span>
        </StateLine>
      ) : (
        words && <h2 className="flex min-h-9 min-w-0 items-center text-title leading-tight font-semibold tracking-[-0.025em] wrap-anywhere">{words}</h2>
      )}
      {buttons}
    </div>
  )
}

function HeadButton({ button, main, extension, presses, onPress }: { button: ViewButton; main?: boolean } & Shared) {
  // Red words here; the filled red is for the last question.
  const variant = button.danger ? 'destructive' : main ? 'primary' : 'secondary'
  return (
    <Button variant={variant} loading={presses.busy(button)} disabled={!extension.answers} onClick={() => onPress(button)}>
      {button.label}
    </Button>
  )
}

const menuItems = (menu: ViewButton[], { extension, presses, onPress }: Shared, row?: string): ReactNode =>
  menu.map((b) => (
    <MenuItem key={b.action} danger={b.danger} disabled={!extension.answers || presses.busy(b)} onSelect={() => onPress(b, row)}>
      {b.label}
    </MenuItem>
  ))

/** How the last press at a place ended, or that it is still under way. */
function Said({ presses, block, row, className }: { presses: Presses; block?: string; row?: string; className?: string }) {
  const at = { block, row }
  return <Spoken said={presses.said(at)} late={presses.late(at)} className={className} />
}

function Spoken({ said, late, className }: { said?: Words; late: boolean; className?: string }) {
  if (!said && !late) return null
  return (
    <span role={said ? 'alert' : 'status'} className={cn('block text-caption text-pretty break-words', said ? { danger: 'text-danger', warning: 'text-warning' }[said.tone] : 'text-fg-muted', className)}>
      {said?.text ?? 'Still working on it'}
    </span>
  )
}

function BlockView({ block: b, ...shared }: { block: Block } & Shared) {
  switch (b.kind) {
    case 'rows':
      return <Rows block={b} {...shared} />
    case 'figures':
      return (
        <section>
          {b.title && <h2 className="mb-4 px-1 text-subtitle font-semibold tracking-[-0.01em]">{b.title}</h2>}
          <dl className="grid grid-cols-2 gap-x-6 gap-y-6 px-1 sm:flex sm:flex-wrap sm:gap-x-14">
            {b.items.map((f) => (
              <div key={f.label} className="flex min-w-0 flex-col gap-1">
                <dt className="text-caption break-words text-fg-muted">{f.label}</dt>
                <dd className="text-title font-semibold tracking-[-0.015em] break-words tabular-nums">
                  <Value value={f.value} />
                </dd>
              </div>
            ))}
          </dl>
        </section>
      )
    case 'chart':
      return (
        <Group title={b.title}>
          <div className="p-5">
            <TimeChart label={b.title} times={b.times} step={b.stepMs} series={b.series} unit={b.measure.unit} format={b.measure.format} height={170} legend={b.series.length > 1} />
          </div>
        </Group>
      )
    case 'log': {
      const text = b.lines.join('\n')
      return (
        <Group title={b.title} action={<span className="ml-auto flex"><CopyButton value={text} label={b.title ? `Copy ${b.title}` : 'Copy'} /></span>}>
          <pre className="overflow-x-auto px-5 py-4 font-mono text-caption leading-6 select-text">{text}</pre>
        </Group>
      )
    }
  }
}

function Rows({ block: b, ...shared }: { block: Extract<Block, { kind: 'rows' }> } & Shared) {
  const [all, setAll] = useState(false)
  // One more is shown instead of a row that says so.
  const shown = all || b.rows.length <= ROWS + 1 ? b.rows : b.rows.slice(0, ROWS)
  const { add } = b
  const { presses, extension, onPress } = shared
  const adding = !!add && presses.busy(add)
  return (
    <Group title={b.title}>
      {shown.map((r) => (
        <RowView key={r.id} block={b.id} row={r} {...shared} />
      ))}
      <ShowMore left={b.rows.length - shown.length} onPress={() => setAll(true)} />
      {b.rows.length === 0 && b.empty && <EmptyRow>{b.empty}</EmptyRow>}
      {add && (
        <ActionRow icon={adding ? <Spinner /> : <Plus />} disabled={adding || !extension.answers} danger={add.danger} onPress={() => onPress(add)}>
          <span className="min-w-0">
            {add.label}
            <Said presses={presses} block={b.id} className="mt-0.5 font-normal" />
          </span>
        </ActionRow>
      )}
    </Group>
  )
}

function RowView({ block, row: r, ...shared }: { block: string; row: RowOf } & Shared) {
  const { extension, presses, onPress } = shared
  const at = { block, row: r.id }
  const [said, late] = [presses.said(at), presses.late(at)]
  const busyInMenu = r.menu.some(presses.busy)
  return (
    <Row
      lead={r.state && <Dot tone={r.state.tone} className={r.state.busy ? 'animate-pulse-dot' : undefined} />}
      title={r.title}
      // One that opens says the rest there.
      whole={!r.way}
      note={
        r.note || said || late ? (
          <>
            {r.note}
            <Spoken said={said} late={late} className={r.note ? 'mt-0.5' : undefined} />
          </>
        ) : undefined
      }
      // A long one gives way to a title that needs the room.
      value={r.value && (r.title.length > 40 ? <span className="block truncate sm:max-w-48"><Value value={r.value} /></span> : <Value value={r.value} />)}
      to={r.way && r.way.to !== 'link' ? wayLink(extension.id, r.way) : undefined}
      href={r.way?.to === 'link' ? r.way.url : undefined}
      menu={r.menu.length > 0 ? menuItems(r.menu, shared, r.title) : undefined}
      menuLabel={`More for ${r.title}`}
    >
      {r.press || busyInMenu ? (
        <>
          {busyInMenu && <Spinner className="size-3.5" label="Working on it" />}
          {r.press && (
            <Button size="sm" variant={r.press.danger ? 'destructive' : 'secondary'} loading={presses.busy(r.press)} disabled={!extension.answers} onClick={() => onPress(r.press!, r.title)}>
              {r.press.label}
            </Button>
          )}
        </>
      ) : undefined}
    </Row>
  )
}

/** Ready to be read, but for a moment: that is said as how long ago it was. */
function Value({ value }: { value: ViewValue }) {
  return value.at ? <Moment at={value.at} /> : value.text
}

function Moment({ at }: { at: string }) {
  const now = useNow(30_000)
  return (
    <time dateTime={at} title={absoluteTime(at)}>
      {relativeTime(at, now)}
    </time>
  )
}
