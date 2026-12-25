import { Provider as Tooltips } from '@radix-ui/react-tooltip'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test, vi } from 'vitest'
import type { CatalogExtension, Extension } from '@/lib/extensions'
import { keys } from '@/lib/queries'
import { ExtensionsPane } from './ExtensionsPane'
import { Standing } from './Standing'

vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: ReactNode }) => <a>{children}</a>, useNavigate: () => () => {} }))

const extension = (more: Partial<Extension>) => ({ id: more.name, name: 'Errors', label: 'Running', tone: 'success', busy: false, standing: { reviewed: true, from: '' }, ...more }) as Extension
const plain = (page: ReactNode) => renderToStaticMarkup(<Tooltips>{page}</Tooltips>).replace(/<[^>]*>/g, '\n').split('\n').filter(Boolean)

function words(installed: Extension[], catalog: Array<Partial<CatalogExtension>> = []) {
  const qc = new QueryClient()
  qc.setQueryData(keys.extensions, installed)
  qc.setQueryData(keys.extensionCatalog, catalog)
  return plain(
    <QueryClientProvider client={qc}>
      <ExtensionsPane />
    </QueryClientProvider>,
  )
}

test('says in one word that there is an update, and still that something is wrong', () => {
  const update = { version: '0.2.0' } as Extension['update']
  expect(words([extension({}), extension({ name: 'Lamp', update }), extension({ name: 'Tripwire', update, tone: 'danger', label: 'Down' })]).slice(0, 6)).toEqual(['Errors', 'Running', 'Lamp', 'Update', 'Tripwire', 'Down · Update'])
})

test('marks the ones nobody has reviewed', () => {
  const qc = new QueryClient()
  qc.setQueryData(keys.extensions, [extension({}), extension({ name: 'Lamp', standing: { reviewed: false, from: 'github.com/someone/lamp' } })])
  qc.setQueryData(keys.extensionCatalog, [])
  const page = renderToStaticMarkup(
    <QueryClientProvider client={qc}>
      <ExtensionsPane />
    </QueryClientProvider>,
  )
  expect(page.match(/aria-label="Not reviewed"/g)).toHaveLength(1)
  expect(page.indexOf('Lamp')).toBeLessThan(page.indexOf('aria-label="Not reviewed"'))
})

test('offers nothing whose name is taken, as by one in development', () => {
  const offered = [{ id: 'errors', name: 'Errors', about: 'Finds errors.', installed: false }, { id: 'tripwire', name: 'Tripwire', about: 'Tells of thieves.', installed: false }]
  const said = words([extension({ name: 'errors' })], offered)
  expect(said).not.toContain('Finds errors.')
  expect(said).toContain('Tells of thieves.')
})

test('says of one without an address that it is in development', () => {
  expect(plain(<Standing standing={{ reviewed: false, from: '' }} />)).toEqual(['In development'])
  expect(plain(<Standing standing={{ reviewed: false, from: 'github.com/someone/lamp' }} />)).toEqual(['Not reviewed'])
})
