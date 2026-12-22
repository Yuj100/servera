import { describe, expect, it } from 'vitest'
import type { EnvComparison, Environment } from '@/lib/types'
import { partsOf, requestOf, shortName, sourcesFor, suggestedOf, takenOf, toggleOne, togglePart } from './sync'

const comparison: EnvComparison = {
  services: [
    {
      serviceId: 'api',
      name: 'api',
      settings: [
        { path: 'deploy.startCommand', from: 'serve --fast', to: null, suggested: true },
        { path: 'deploy.replicas', from: 1, to: 3, suggested: false },
      ],
      variables: [
        { key: 'NEW', change: 'added', suggested: true },
        { key: 'KEY', change: 'changed', suggested: false },
        { key: 'TOKEN', change: 'added', sealed: true, suggested: false },
      ],
    },
    { serviceId: 'fn', name: 'fn', settings: [{ path: 'source.bundle', from: 'a1', to: 'b2', suggested: true }], variables: [] },
  ],
  shared: [{ key: 'OLD', change: 'removed', suggested: false }],
}
const parts = partsOf(comparison)
const [api, fn, shared] = parts

describe('what Sync lists', () => {
  it('has what this environment has first, then what it gets', () => {
    expect(api.rows.map((r) => [r.name, r.values ? [r.values.now, r.values.next] : r.word])).toEqual([
      ['Start command', [null, 'serve --fast']],
      ['Replicas', ['3', '1']],
      ['NEW', 'Added'],
      ['KEY', 'Edited'],
      ['TOKEN', 'Added'],
    ])
  })

  it('does not show the fingerprint of a function’s code', () => {
    expect(fn.rows[0]).toMatchObject({ name: 'Code', word: 'Edited' })
    expect(fn.rows[0].values).toBeUndefined()
  })

  it('leaves out the shared variables when they are the same', () => {
    expect(shared.name).toBe('Shared Variables')
    expect(partsOf({ ...comparison, shared: [] }).map((p) => p.name)).toEqual(['api', 'fn'])
    expect(partsOf({ services: [], shared: [] })).toEqual([])
  })
})

describe('what is chosen', () => {
  const chosen = suggestedOf(parts)

  it('starts from what the server suggests', () => {
    expect(requestOf(parts, chosen)).toEqual({
      count: 3,
      body: {
        services: [
          { serviceId: 'api', paths: ['deploy.startCommand'], keys: ['NEW'] },
          { serviceId: 'fn', paths: ['source.bundle'], keys: [] },
        ],
        shared: [],
      },
    })
    expect([api, fn, shared].map((p) => takenOf(p, chosen))).toEqual(['some', 'all', 'none'])
  })

  it('takes a part as a whole but never a sealed variable', () => {
    const all = togglePart(api, chosen)
    expect(takenOf(api, all)).toBe('all')
    expect(requestOf([api], all).body.services).toEqual([{ serviceId: 'api', paths: ['deploy.startCommand', 'deploy.replicas'], keys: ['NEW', 'KEY'] }])
    expect(requestOf([api], togglePart(api, all)).count).toBe(0)
  })

  it('takes and leaves one', () => {
    const old = shared.rows[0].id
    const more = toggleOne(old, chosen)
    expect(requestOf(parts, more).body.shared).toEqual(['OLD'])
    expect(toggleOne(old, more)).toEqual(chosen)
  })

  it('forgets what no longer differs', () => {
    expect(requestOf([api], chosen).count).toBe(2)
  })
})

describe('the environments to copy from', () => {
  const env = (id: string, number?: number) => ({ id, name: id, ...(number && { preview: { number, title: 'Faster checkout' } }) }) as Environment
  const all = [env('production'), env('pr-42', 42), env('staging')]

  it('lists the previews last, and never the one that is open', () => {
    expect(sourcesFor(all, all[0]).map((e) => e.id)).toEqual(['staging', 'pr-42'])
    expect(sourcesFor(all, all[1]).map((e) => e.id)).toEqual(['production', 'staging'])
  })

  it('calls a preview by its number', () => {
    expect(all.map(shortName)).toEqual(['production', '#42', 'staging'])
  })
})
