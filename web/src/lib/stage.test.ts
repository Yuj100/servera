import { beforeAll, describe, expect, it, vi } from 'vitest'
import { stageTransition } from './stage'

beforeAll(() => {
  vi.stubGlobal('window', { matchMedia: () => ({ matches: false }) })
  vi.stubGlobal('document', { querySelectorAll: () => [] })
  return () => vi.unstubAllGlobals()
})

describe('the view transition of a step', () => {
  const home = { pathname: '/', search: {} }
  const map = { pathname: '/projects/p1', search: { env: 'e1' } }
  const service = { pathname: '/projects/p1', search: { service: 's1' } }

  it('comes closer to a project and goes back from it', () => {
    expect(stageTransition({ fromLocation: home, toLocation: map })).toEqual(['project-open'])
    expect(stageTransition({ fromLocation: map, toLocation: home })).toEqual(['project-close'])
  })

  it('has none where the map is not what is shown', () => {
    expect(stageTransition({ fromLocation: home, toLocation: service })).toBe(false)
    expect(stageTransition({ fromLocation: service, toLocation: home })).toBe(false)
    expect(stageTransition({ fromLocation: map, toLocation: service })).toBe(false)
    expect(stageTransition({ toLocation: map })).toBe(false)
    expect(stageTransition({ fromLocation: map, toLocation: { pathname: '/projects/p1/logs' } })).toBe(false)
  })
})
