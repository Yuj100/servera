import { expect, test } from 'vitest'
import type { DBExtension } from '@/lib/types'
import { chosen, inShort, shelves } from './extensions'

const ext = (name: string, category: string, p: Partial<DBExtension> = {}): DBExtension => ({ name, category, version: '1.0', installed: null, comment: `${name} comment`, preload: false, declared: false, ...p })
const ALL = [
  ext('plpgsql', 'Languages & development', { installed: '1.0' }),
  ext('citext', 'Data types', { installed: '1.6' }),
  ext('timescaledb', 'Time series & analytics', { preload: true, declared: true }),
  ext('vector', 'AI & search'),
  ext('rum', 'AI & search'),
  ext('postgis', 'Geography'),
  ext('h3', 'Geography'),
  ext('own_thing', 'Something else'),
]
const names = (list: ReturnType<typeof shelves>) => Object.fromEntries(list.map((s) => [s.title, s.items.map((e) => e.name)]))

test('knows which ones a person chose', () => {
  expect(chosen(ALL).map((e) => e.name)).toEqual(['citext', 'timescaledb'])
})

test('names them in a few words', () => {
  expect(inShort([])).toBe('None')
  expect(inShort([ext('citext', 'x'), ext('vector', 'x')])).toBe('vector, citext')
  expect(inShort([ext('citext', 'x'), ext('pg_trgm', 'x'), ext('hstore', 'x'), ext('postgis', 'x')])).toBe('postgis and 3 more')
})

test('puts the installed ones first, then the popular ones, then the rest by category', () => {
  const list = shelves(ALL, new Set(['citext', 'timescaledb']))
  expect(list.map((s) => s.title)).toEqual(['Installed', 'Popular', 'AI & search', 'Geography', 'Other'])
  expect(names(list)).toEqual({ Installed: ['citext', 'timescaledb'], Popular: ['vector', 'postgis'], 'AI & search': ['rum'], Geography: ['h3'], Other: ['own_thing'] })
})

test('one that was just installed keeps its place', () => {
  const now = ALL.map((e) => (e.name === 'vector' ? { ...e, installed: '0.8' } : e))
  expect(names(shelves(now, new Set(['citext']))).Popular).toContain('vector')
})

test('finds by name, by category and by the name everyone uses', () => {
  expect(names(shelves(ALL, new Set(), 'geo'))).toEqual({ Geography: ['h3', 'postgis'] })
  expect(names(shelves(ALL, new Set(), 'PGVector '))).toEqual({ 'AI & search': ['vector'] })
  expect(shelves(ALL, new Set(), 'nothing like it')).toEqual([])
  // The one that starts with it comes first.
  expect(names(shelves([ext('ah3', 'Geography'), ext('h3', 'Geography')], new Set(), 'h3')).Geography).toEqual(['h3', 'ah3'])
})
