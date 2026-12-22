import { afterEach, expect, it, vi } from 'vitest'
import { lazyRouteComponent } from './lazyRouteComponent'

afterEach(() => vi.unstubAllGlobals())

it('leaves a missing part to the error page instead of reloading the window', async () => {
  const reload = vi.fn()
  vi.stubGlobal('window', { location: { reload } })
  vi.stubGlobal('sessionStorage', { getItem: () => null, setItem: () => undefined })
  const missing = () => Promise.reject<{ Page: () => null }>(new TypeError('Failed to fetch dynamically imported module: /assets/Page.js'))
  const Page = lazyRouteComponent(missing, 'Page')
  await Page.preload?.()
  expect(() => (Page as unknown as (props: object) => unknown)({})).toThrow('dynamically imported module')
  expect(reload).not.toHaveBeenCalled()
})
