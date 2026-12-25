import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, test } from 'vitest'
import type { ExtensionView, ViewBlock, ViewButton } from '@/lib/extensions'
import { pluralize } from '@/lib/format'
import { asks, buttonId, screenOf, wayOf, type Screen, type State, type Way } from './screen'

// The same pages, and the same outline of what has to be on the screen, are tests in every app.
const PAGES = join(import.meta.dirname, '../../../../../internal/extui/testdata/pages')
const names = readdirSync(PAGES).flatMap((f) => (f.endsWith('.view.json') ? [f.slice(0, -'.view.json'.length)] : []))
const viewOf = (name: string) => JSON.parse(readFileSync(join(PAGES, `${name}.view.json`), 'utf8')) as ExtensionView

const dot = (s: State | undefined) => s && (s.busy ? `(${s.tone}, busy)` : `(${s.tone})`)
const button = (before: string, b: ViewButton | undefined, after: string) => b && `${before}${b.label}${after}${b.danger ? '!' : ''}`
const menu = (all: ViewButton[]) => all.length > 0 && `... ${all.map((b) => button('', b, '')).join(', ')}`
const way = (w: Way | undefined) => w && (w.to === 'page' ? `-> page ${w.page}` : w.to === 'link' ? `-> link ${w.url}` : `-> ${w.to}`)
const line = (indent: string, ...parts: Array<string | false | undefined>) => `${indent}${parts.filter(Boolean).join(' | ')}\n`

/** internal/extui.Outline, from what the components draw. */
function outline(s: Screen): string {
  let out = line('', `# ${s.title}`, s.under && `< ${s.under}`)
  if (s.state) out += line('', dot(s.state), s.state.text, s.state.note)
  if (s.main || s.second || s.menu.length) out += line('', button('[[', s.main, ']]'), button('[', s.second, ']'), menu(s.menu))
  for (const b of s.blocks) {
    out += line('', `## ${b.kind}`, b.title)
    if (b.kind === 'rows') {
      for (const r of b.rows) out += line('  ', dot(r.state), r.title, r.note && `~ ${r.note}`, r.value && `= ${r.value.text}`, way(r.way), button('[', r.press, ']'), menu(r.menu))
      if (b.rows.length === 0 && b.empty) out += line('  ', `~ ${b.empty}`)
      if (b.add) out += line('  ', button('+ ', b.add, ''))
    } else if (b.kind === 'figures') {
      for (const f of b.items) out += line('  ', f.label, `= ${f.value.text}`)
    } else if (b.kind === 'chart') {
      for (const l of b.series) out += line('  ', l.name, pluralize(l.values.length, 'value'), pluralize(l.values.filter((v) => v === null).length, 'gap'))
    } else {
      for (const l of b.lines) out += line('  ', `> ${l}`)
    }
  }
  return out
}

test('has the shared pages to hold itself against', () => expect(names.length).toBeGreaterThan(5))

test.each(names)('draws all of %s', (name) => {
  expect(outline(screenOf(viewOf(name)))).toBe(readFileSync(join(PAGES, `${name}.outline.txt`), 'utf8'))
})

describe('what a newer server may send', () => {
  const page = (more: Partial<ExtensionView>) => screenOf({ page: 'home', title: 'Errors', blocks: [], ...more })

  test('a tone nobody knows here is nothing special', () => {
    expect(page({ state: { tone: 'glowing' as 'neutral', busy: false, text: 'Odd' } }).state).toMatchObject({ tone: 'neutral', text: 'Odd' })
  })
  test('nor is a kind of block, and what stands around it stays', () => {
    const log = { id: 'b', kind: 'log', lines: ['one'] }
    expect(page({ blocks: [{ id: 'a', kind: 'hologram' }, log] }).blocks.map((b) => b.id)).toEqual(['b'])
  })
  test('what destroys comes last in a menu', () => {
    const b = (label: string, danger?: boolean) => ({ action: label, label, danger, seen: '' })
    expect(page({ menu: [b('Delete', true), b('Rename')] }).menu.map((m) => m.label)).toEqual(['Rename', 'Delete'])
  })
  test('a place without anything in it leads nowhere, and neither does a program', () => {
    expect([wayOf({}), wayOf({ url: 'javascript:alert(1)' })]).toEqual([undefined, undefined])
    expect(wayOf({ url: 'https://status.example.com' })).toEqual({ to: 'link', url: 'https://status.example.com' })
  })
})

test('a chart has a time for each value and is said in its unit', () => {
  const chart = (unit: ViewBlock['unit'], values: Array<number | null>) => {
    const b = screenOf({ page: 'home', title: '', blocks: [{ id: 'c', kind: 'chart', unit, from: '2026-12-25T12:00:00Z', step: 300, series: [{ name: 'api', values }] }] }).blocks[0]
    if (b.kind !== 'chart') throw new Error(b.kind)
    return b
  }
  const slow = chart('seconds', [0.24, null, 90])
  expect(slow.times).toEqual(['2026-12-25T12:00:00.000Z', '2026-12-25T12:05:00.000Z', '2026-12-25T12:10:00.000Z'])
  expect(slow.series[0].values.map((v) => v && slow.measure.format(v))).toEqual(['240 ms', null, '1 min 30 s'])
  const said = (unit: string, v: number) => chart(unit as 'count', [v]).measure.format(v)
  expect([said('bytes', 1536), said('percent', 48), said('count', 1204), said('parsecs', 3)]).toEqual(['1.5 KB', '48%', '1,204', '3'])
})

test('tells buttons with the same name on different rows apart', () => {
  const b = { action: 'hide', label: 'Hide…', seen: '' }
  expect(buttonId({ ...b, block: 'parts', row: 'web' })).not.toBe(buttonId({ ...b, block: 'parts', row: 'pay' }))
  expect([asks(b), asks({ ...b, confirm: 'Sure?' }), asks({ ...b, fields: [] })]).toEqual([false, true, false])
})
