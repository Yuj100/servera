import { describe, expect, it } from 'vitest'
import type { DomainsState } from '@/lib/types'
import { asName, movesByItself, moveNote, namesUnder, newNames, sharedDomain, standing } from './move'

const check = (host: string, detail: string, ok = false) => ({ host, detail, ok })
const now: DomainsState = { panel: 'a1b2c.servera.run', base: 'a1b2c.servera.run', panelUrl: 'https://a1b2c.servera.run', free: true, fixed: false, tunnel: false, signInProviders: 0, passkeys: 0, todo: [] }
const move = (o: Partial<NonNullable<DomainsState['move']>> = {}): DomainsState => ({
  ...now,
  move: {
    id: 'm',
    origin: 'dashboard',
    panel: 'servera.example.com',
    base: 'apps.example.com',
    startedAt: '2026-12-22T00:00:00Z',
    proven: false,
    renames: 3,
    checks: [check('servera.example.com', 'servera.example.com does not resolve yet: create its DNS record'), check('servera-check-ab12.apps.example.com', 'Checking…')],
    records: [
      { type: 'A', name: 'servera.example.com', value: '203.0.113.1' },
      { type: 'A', name: '*.apps.example.com', value: '203.0.113.1' },
    ],
    ...o,
  },
})

describe('namesUnder', () => {
  it('puts the dashboard and the services under one domain', () => {
    expect(namesUnder('example.com')).toEqual({ panel: 'servera.example.com', base: 'apps.example.com' })
  })
  it('takes what people paste', () => {
    expect(namesUnder(' https://Example.com/path?x=1 ').panel).toBe('servera.example.com')
    expect(namesUnder('*.example.com').base).toBe('apps.example.com')
    expect(namesUnder('example.com:8443').base).toBe('apps.example.com')
    expect(namesUnder('  ')).toEqual({ panel: '', base: '' })
  })
})

it('reads a name out of an address', () => {
  expect(asName('https://Servera.example.com/settings')).toBe('servera.example.com')
  expect(asName('*.apps.example.com')).toBe('apps.example.com')
})

describe('sharedDomain', () => {
  it('names where the records are made', () => {
    expect(sharedDomain(['servera.example.com', '*.apps.example.com'])).toBe('example.com')
    expect(sharedDomain(['*.apps.example.co.uk', 'servera.example.co.uk'])).toBe('example.co.uk')
    expect(sharedDomain(['servera.example.com'])).toBe('example.com')
    expect(sharedDomain(['*.example.com'])).toBe('example.com')
  })
  it('names none for two different domains', () => {
    expect(sharedDomain(['servera.example.com', '*.apps.example.org'])).toBeNull()
  })
})

describe('standing', () => {
  const h = 'servera.example.com'
  const says = (detail: string) => standing(check(h, detail))
  it('tells what comes by itself from what has to be changed', () => {
    expect(standing(check(h, 'Answers as this installation', true))).toEqual({ is: 'ok', says: 'Ready' })
    expect(standing(undefined).is).toBe('waiting')
    expect(says('Checking…')).toEqual({ is: 'waiting', says: 'Looking…' })
    expect(says(`${h} does not resolve yet: create its DNS record`)).toEqual({ is: 'waiting', says: 'No record yet' })
    expect(says(`${h} points here, but its certificate is not issued yet (it takes a minute once DNS points here)`).says).toBe('Waiting for certificate')
    expect(says(`${h} does not answer: its DNS may point at another address, or a firewall closes ports 80 and 443`)).toMatchObject({ is: 'wrong', says: 'Does not answer' })
    expect(says(`${h} answers, but not as this installation (HTTP 404): its DNS may point at another server`)).toMatchObject({ is: 'wrong', says: 'Points elsewhere' })
    expect(says(`${h} answers as another Servera installation: its DNS points elsewhere`).says).toBe('Points elsewhere')
  })
  it('keeps words it does not know', () => {
    expect(says(`${h}: too many redirects`)).toEqual({ is: 'wrong', says: 'Could not be checked', fix: 'Too many redirects' })
  })
})

describe('newNames', () => {
  it('gives each new name its records and its check', () => {
    const [panel, base] = newNames(move())
    expect(panel).toMatchObject({ name: 'servera.example.com', records: [{ type: 'A', value: '203.0.113.1' }], check: { host: 'servera.example.com' } })
    expect(base).toMatchObject({ name: '*.apps.example.com', check: { host: 'servera-check-ab12.apps.example.com' } })
  })
  it('leaves out a name that stays', () => {
    const d = { ...move({ checks: [check('servera.example.com', 'Answers as this installation', true), check('servera-check-ab12.apps.example.com', 'Checking…')] }), panel: 'servera.example.com' }
    expect(newNames(d).map((n) => n.name)).toEqual(['*.apps.example.com'])
  })
  it('lists a name that stays when it holds the move up', () => {
    const d = { ...move({ checks: [check('servera.example.com', 'servera.example.com does not answer: …')] }), panel: 'servera.example.com', base: 'apps.example.com' }
    expect(newNames(d)).toMatchObject([{ name: 'servera.example.com', records: [] }])
  })
})

describe('moveNote', () => {
  it('says nothing without a move, or for the address that stays', () => {
    expect(moveNote(now, 'panel')).toBeNull()
    expect(moveNote({ ...move(), base: 'apps.example.com' }, 'base')).toBeNull()
  })
  it('says where it goes and what it waits for', () => {
    expect(moveNote(move(), 'panel')).toEqual({ text: 'Moving to servera.example.com: no DNS record yet', tone: 'warning' })
    expect(moveNote(move(), 'base')?.text).toBe('Moving to *.apps.example.com')
    expect(moveNote(move({ proven: true }), 'panel')?.text).toBe('Ready to move to servera.example.com')
  })
  it('goes by itself when the installer asked, unless sign-in providers wait for the address', () => {
    const env = move({ origin: 'env', proven: true })
    expect(movesByItself(env)).toBe(true)
    expect(moveNote(env, 'panel')?.text).toBe('Moving to servera.example.com: no DNS record yet')
    expect(movesByItself({ ...env, signInProviders: 1 })).toBe(false)
    const stuck = { ...env, move: { ...env.move!, error: 'the name is taken' } }
    expect(moveNote(stuck, 'panel')).toEqual({ text: 'Could not move to servera.example.com: the name is taken', tone: 'danger' })
    expect(moveNote(stuck, 'base')).toEqual({ text: 'Could not move to *.apps.example.com', tone: 'danger' })
    expect(moveNote({ ...stuck, panel: 'servera.example.com' }, 'base')?.text).toBe('Could not move to *.apps.example.com: the name is taken')
  })
})
