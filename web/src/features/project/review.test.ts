import { describe, expect, it } from 'vitest'
import type { CanvasService, EnvironmentChanges } from '@/lib/types'
import { authorOf, discardAll, isInStep, reviewOf } from './review'

type Entry = EnvironmentChanges['services'][number]

const entry = (name: string, changes: Partial<Entry['changes']>) =>
  ({
    service: { id: name, name },
    changes: { deploymentId: 'd', fields: [], settings: [], variables: [], shared: [], variablesRestorable: true, ...changes },
  }) as unknown as Entry

const log = { key: 'LOG_LEVEL', change: 'edited' as const, by: 'Ada', at: '2026-01-02T00:00:00Z' }

describe('what waits for a deploy', () => {
  const review = reviewOf([
    entry('api', {
      fields: [{ path: 'deploy.replicas', from: 1, to: 3, by: 'Ada', at: '2026-01-01T00:00:00Z' }],
      settings: ['deploy', 'backup'],
      variables: [{ key: 'STRIPE_KEY', change: 'added', by: 'Ada', at: '2026-01-03T00:00:00Z' }],
      shared: [log],
    }),
    entry('worker', { shared: [log, { key: 'DSN', change: 'removed' }] }),
  ])

  it('lists each change once, a shared variable apart from the services that use it', () => {
    expect(review.services.map((s) => [s.name, s.rows.map((r) => r.name)])).toEqual([['api', ['Replicas', 'Point-in-time recovery', 'STRIPE_KEY']]])
    expect(review.shared.map((r) => [r.name, r.word])).toEqual([['DSN', 'Deleted'], ['LOG_LEVEL', 'Edited']])
    expect(review.others.map((s) => s.name)).toEqual(['worker'])
    expect(review.count).toBe(5)
  })

  it('says what runs now and what will', () => {
    expect(review.services[0].rows[0].values).toEqual({ now: '1', next: '3', unset: '1', code: false })
  })

  it('does not show the fingerprint of a function’s code', () => {
    const [code] = reviewOf([entry('fn', { fields: [{ path: 'source.bundle', from: 'a1b2', to: 'c3d4' }] })]).services[0].rows
    expect(code).toMatchObject({ name: 'Code', word: 'Edited' })
    expect(code.values).toBeUndefined()
  })

  it('knows when the canvas is ahead of the list', () => {
    const waits = (id: string, changes: number) => ({ service: { id }, changes }) as unknown as CanvasService
    const list = [entry('api', { shared: [log] })]
    expect(isInStep([waits('api', 1)], list)).toBe(true)
    expect(isInStep([waits('api', 2)], list)).toBe(false)
    expect(isInStep([waits('api', 1), waits('web', 1)], list)).toBe(false)
  })

  it('names the author of most changes once, with their last', () => {
    expect(authorOf(review.services[0].rows)).toEqual({ by: 'Ada', at: '2026-01-03T00:00:00Z' })
    const [replicas, , stripe] = review.services[0].rows
    expect(authorOf([{ ...replicas, by: 'Grace' }, replicas, stripe])?.by).toBe('Ada')
    expect(authorOf([])).toBeNull()
  })

  it('puts back everything that has a way back, and says what stays', () => {
    expect(discardAll(review)).toEqual({
      undo: [{ serviceId: 'api', name: 'api', keys: ['STRIPE_KEY'], paths: ['deploy.replicas', 'backup'] }],
      count: 3,
      kept: ['DSN', 'LOG_LEVEL'],
    })
  })

  it('says where a variable leads now, in names', () => {
    const at = (from: string, to: string) => reviewOf([entry('api', { variables: [{ key: 'DATABASE_URL', change: 'edited', from, to }] })], [{ name: 'PostgreSQL', slug: 'postgresql' }, { name: 'PostgreSQL (22 Dec, 11:56)', slug: 'postgresql-22-dec-11-56' }]).services[0].rows[0].values
    expect(at('${{PostgreSQL.DATABASE_URL}}', '${{postgresql-22-dec-11-56.DATABASE_URL}}')).toEqual({ now: 'PostgreSQL', next: 'PostgreSQL (22 Dec, 11:56)', code: false })
    expect(at('${{postgresql.DATABASE_URL}}', '${{postgresql.POOL_URL}}')).toMatchObject({ now: 'PostgreSQL DATABASE_URL', next: 'PostgreSQL POOL_URL' })
    expect(at('${{shared.DSN}}', '${{gone.DSN}}')).toMatchObject({ now: 'Shared', next: 'gone' })
    expect(at('', '')).toBeUndefined()
    expect(at('${{PostgreSQL.DATABASE_URL}}', '${{ postgresql.DATABASE_URL }}')).toBeUndefined()
  })

  it('names the service a reference leads to where one is called what another one was', () => {
    const at = (from: string, to: string) => reviewOf([entry('app', { variables: [{ key: 'URL', change: 'edited', from, to }] })], [{ name: 'main', slug: 'postgres' }, { name: 'Postgres', slug: 'postgres-2' }]).services[0].rows[0].values
    expect(at('${{main.URL}}', '${{postgres.URL}}')).toMatchObject({ now: 'main', next: 'Postgres' })
  })

  it('keeps variables of a deployment that did not keep its own', () => {
    const old = reviewOf([entry('api', { variables: [{ key: 'A', change: 'edited' }], variablesRestorable: false })])
    expect(discardAll(old)).toEqual({ undo: [], count: 0, kept: ['A'] })
  })
})
