import { describe, expect, it } from 'vitest'
import { target, type Planned, type Variable } from './plans'
import { asked, choices, NEW, OWN, ownValue, places } from './values'

const person = (name: string, more: Partial<Variable> = {}): Variable => ({ name, apps: ['shop'], from: 'person', ...more })
const planned = (variables: Variable[], more: Partial<Planned> = {}, plan: Partial<Planned['plan']> = {}): Planned => ({
  id: 'p',
  expiresAt: '',
  address: true,
  databases: [],
  plan: { kind: 'app', name: 'shop', summary: '', apps: [{ name: 'shop', dir: '', stack: 'Node.js', answers: true }], databases: [], variables, notes: [], left: [], files: 1, bytes: 1, ...plan },
  ...more,
})
const nothing = { values: {}, start: {}, databases: {} }
const DATABASE = person('DATABASE_URL', { from: 'database', of: 'Postgres' })
const postgres = { databases: [{ kind: 'postgres' as const, name: 'Postgres', apps: ['shop'] }] }

describe('what a person is asked', () => {
  it('asks only for what nobody else knows', () => {
    const p = planned([person('STRIPE_KEY'), person('SENTRY_DSN', { optional: true }), DATABASE, person('AUTH_SECRET', { from: 'secret' }), person('SITE_URL', { from: 'address' })], {}, postgres)
    const a = asked(p, {}, false)
    expect(a.fields.map((v) => v.name)).toEqual(['STRIPE_KEY'])
    expect(a.optional.map((v) => v.name)).toEqual(['SENTRY_DSN'])
    expect(a.own).toEqual([])
  })

  it('does not ask for what the own .env has', () => {
    const p = planned([person('STRIPE_KEY', { own: true }), person('OTHER', { own: true })])
    const a = asked(p, { '': { STRIPE_KEY: 'sk_test' } }, false)
    expect(a.own.map((v) => v.name)).toEqual(['STRIPE_KEY'])
    expect(a.fields.map((v) => v.name)).toEqual(['OTHER'])
  })

  it('asks a new version only for what is new since', () => {
    const p = planned([person('STRIPE_KEY'), person('NEW_KEY')], { update: { projectId: 'x', project: 'shop', environmentId: 'e', environment: 'production', services: { shop: 's' }, ask: ['NEW_KEY'] } })
    expect(asked(p, {}, true).fields.map((v) => v.name)).toEqual(['NEW_KEY'])
    expect(asked(p, {}, false).fields.map((v) => v.name)).toEqual(['STRIPE_KEY', 'NEW_KEY'])
  })

  it('reads the .env of the app first, then those around it', () => {
    const p = planned([], {}, { apps: [{ name: 'api', dir: 'apps/api', stack: 'Node.js', answers: true }] })
    const v = person('KEY', { apps: ['api'] })
    expect(ownValue(v, p, { '': { KEY: 'root' }, 'apps/api': { KEY: 'api' } })).toBe('api')
    expect(ownValue(v, p, { '': { KEY: 'root' }, 'apps/web': { KEY: 'web' } })).toBe('root')
    expect(ownValue(v, p, { 'apps/web': { KEY: 'web' } })).toBeUndefined()
  })
})

describe('where a database is', () => {
  it('is a new one unless somebody chooses', () => {
    const p = planned([DATABASE], { databases: [{ kind: 'postgres', serviceId: 'db1', name: 'postgres' }, { kind: 'redis', serviceId: 'r', name: 'cache' }] }, postgres)
    expect(places(p, {})[0].among.map((w) => w.id)).toEqual([NEW, 'db1'])
    expect(choices(p, {}, nothing, false).databases).toEqual({ postgres: NEW })
    expect(choices(p, {}, { ...nothing, databases: { postgres: 'db1' } }, false).databases).toEqual({ postgres: 'db1' })
  })

  it('stays where the .env says when that is another server', () => {
    const address = 'postgres://me:p%40ss@db.example.com:5432/shop'
    const p = planned([{ ...DATABASE, own: true }], {}, { databases: [{ ...postgres.databases[0], elsewhere: true }] })
    expect(places(p, { '': { DATABASE_URL: address } })[0].among[0]).toEqual({ id: OWN, name: 'db.example.com' })
    const c = choices(p, { '': { DATABASE_URL: address } }, nothing, false)
    expect(c.databases).toEqual({})
    expect(c.answers).toEqual({ DATABASE_URL: address })
    expect(choices(p, { '': { DATABASE_URL: address } }, { ...nothing, databases: { postgres: NEW } }, false)).toMatchObject({ databases: { postgres: NEW }, answers: {} })
  })

  it('takes along the secrets it was written with, and leaves them behind with it', () => {
    const p = planned([person('ENCRYPTION_KEY', { from: 'secret', of: 'Postgres', own: true }), { ...DATABASE, own: true }], {}, { databases: [{ ...postgres.databases[0], elsewhere: true }] })
    const env = { '': { DATABASE_URL: 'postgres://db.example.com/shop', ENCRYPTION_KEY: 'mine' } }
    expect(asked(p, env, false)).toEqual({ fields: [], own: [], optional: [] })
    expect(places(p, env)[0].among[0]).toEqual({ id: OWN, name: 'db.example.com' })
    expect(choices(p, env, nothing, false).answers).toEqual({ DATABASE_URL: 'postgres://db.example.com/shop', ENCRYPTION_KEY: 'mine' })
    expect(choices(p, env, { ...nothing, databases: { postgres: NEW } }, false).answers).toEqual({})
  })

  it('never shows the password of an address', () => {
    const p = planned([{ ...DATABASE, own: true }], {}, { databases: [{ ...postgres.databases[0], elsewhere: true }] })
    for (const address of ['postgres://u:secret@h.example.com/x', 'mongodb+srv://u:secret@c0.example.net/x', 'host=db password=secret', 'postgres://u:sec/ret@h/x'])
      expect(places(p, { '': { DATABASE_URL: address } })[0].among[0].name).not.toContain('sec')
  })
})

describe('what Deploy sends', () => {
  it('names what stays empty on purpose', () => {
    const c = choices(planned([person('A'), person('B'), person('C', { optional: true })]), {}, { ...nothing, values: { A: 'one', B: '  ', C: '' } }, false)
    expect(c.answers).toEqual({ A: 'one' })
    expect(c.without).toEqual(['B'])
  })

  it('sends the values of the .env, and what was changed in them', () => {
    const p = planned([person('A', { own: true }), person('B', { own: true }), person('C', { own: true })])
    const env = { '': { A: '1', B: '2', C: '3' } }
    const c = choices(p, env, { ...nothing, values: { B: 'other', C: '' } }, false)
    expect(c.answers).toEqual({ A: '1', B: 'other' })
    expect(c.without).toEqual(['C'])
  })

  it('leaves the databases of a new version alone', () => {
    const p = planned([DATABASE], { update: { projectId: 'x', project: 'shop', environmentId: 'e', environment: 'production', services: { shop: 's' }, ask: [] } }, postgres)
    expect(choices(p, {}, nothing, true)).toEqual({ answers: {}, databases: {}, start: {}, without: [], update: true })
  })
})

it('goes where it was dropped, and a new version where the one before it is', () => {
  const open = { projectId: 'p', environmentId: 'e' }
  expect(target(open, false)).toEqual(open)
  expect(target({ workspaceId: 'w' }, false)).toEqual({ workspaceId: 'w' })
  expect(target(open, true)).toEqual({})
})
