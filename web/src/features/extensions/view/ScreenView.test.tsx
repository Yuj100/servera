import { Provider as Tooltips } from '@radix-ui/react-tooltip'
import { readdirSync, readFileSync } from 'node:fs'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test, vi } from 'vitest'
import type { Extension, ExtensionView } from '@/lib/extensions'
import type { Presses } from '../usePresses'
import { screenOf, type Screen } from './screen'
import { ScreenView } from './ScreenView'

vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: ReactNode }) => <a>{children}</a>, useNavigate: () => () => {} }))
// It measures itself, which only a browser can.
vi.mock('@/features/observability/TimeChart', () => ({ TimeChart: ({ series }: { series: Array<{ name: string }> }) => <p>{series.map((l) => l.name).join()}</p> }))

const PAGES = new URL('../../../../../internal/extui/testdata/pages/', import.meta.url)
const presses: Presses = { busy: () => false, late: () => false, said: () => undefined, press: async () => ({ is: 'done' }) }
const extension = { id: 'x1', name: 'Errors', label: 'Running', answers: true, standing: { reviewed: true, from: '' } } as Extension

const page = (screen: Screen, more: Partial<Extension> = {}) =>
  renderToStaticMarkup(
    <Tooltips>
      <ScreenView screen={screen} extension={{ ...extension, ...more }} presses={presses} />
    </Tooltips>,
  )
const plain = (html: string) => html.replace(/<[^>]*>/g, '\n').replaceAll('&#x27;', "'").replaceAll('&quot;', '"').replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&amp;', '&')

/** All words that are on the screen before anything is opened: what is in a menu, and what is past the tenth row, is not. */
function words({ title, under, state, main, second, blocks }: Screen): Array<string | undefined> {
  return [
    under ? title : undefined,
    state?.text,
    state?.note,
    main?.label,
    second?.label,
    ...blocks.flatMap((b) => [
      b.title,
      ...(b.kind === 'rows' ? [...b.rows.slice(0, 10).flatMap((r) => [r.title, r.note, r.value?.at ? undefined : r.value?.text, r.press?.label]), b.add?.label, b.rows.length === 0 ? b.empty : undefined] : []),
      ...(b.kind === 'figures' ? b.items.flatMap((f) => [f.label, f.value.at ? undefined : f.value.text]) : []),
      ...(b.kind === 'chart' ? b.series.map((l) => l.name) : []),
      ...(b.kind === 'log' ? b.lines : []),
    ]),
  ]
}

test.each(readdirSync(PAGES).filter((f) => f.endsWith('.view.json')))('draws every word of %s', (file) => {
  const screen = screenOf(JSON.parse(readFileSync(new URL(file, PAGES), 'utf8')) as ExtensionView)
  const drawn = plain(page(screen))
  expect(words(screen).filter((w) => w && !drawn.includes(w))).toEqual([])
})

test('leaves the action alone in a list that is empty and says nothing', () => {
  const add = { action: 'add', label: 'Add Service', seen: '' }
  const blocks = [{ id: 'a', kind: 'rows', add }, { id: 'b', kind: 'rows' }]
  const drawn = page(screenOf({ page: 'home', title: 'Errors', blocks }))
  expect(plain(drawn).split('\n').filter(Boolean)).toEqual(['Add Service', 'Nothing here'])
  expect(drawn.match(/min-h-\[52px\]/g)).toHaveLength(2)
})

test('presses nothing while the extension does not answer', () => {
  const screen = screenOf(JSON.parse(readFileSync(new URL('error.e1.view.json', PAGES), 'utf8')) as ExtensionView)
  const off = (html: string) => html.match(/<button[^>]*disabled=""/g)?.length ?? 0
  expect([off(page(screen)), off(page(screen, { answers: false }))]).toEqual([0, 2])
})
