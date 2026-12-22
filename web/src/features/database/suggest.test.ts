import { expect, test } from 'vitest'
import type { DBTable } from '@/lib/types'
import type { Catalog } from './catalog'
import { isWhole, suggestMongo, suggestRedis, suggestSQL } from './suggest'

const catalog: Catalog = {
  columns: new Map([
    ['public.orders', ['id', 'user_id', 'total']],
    ['public.users', ['id', 'email', 'fullName']],
    ['billing.invoices', ['id', 'number']],
  ]),
  choices: new Map(),
  refs: new Map(),
}
const at = (text: string, engine: 'postgres' | 'mysql' = 'postgres') => suggestSQL(text.replace('|', ''), text.indexOf('|'), catalog, engine)
const labels = (text: string) => at(text)?.options.map((o) => o.label)

test('offers tables where a table belongs', () => {
  expect(labels('select * from o|')).toEqual(['orders', 'users', 'billing.invoices'])
  expect(at('select * from o|')?.from).toBe(14)
  expect(labels('select * from billing.|')).toEqual(['invoices'])
})

test('offers a table’s columns after its name or its alias, also before the FROM is read', () => {
  expect(labels('select o.| from orders o')).toEqual(['id', 'user_id', 'total'])
  expect(labels('select * from users where users.e|')).toEqual(['id', 'email', 'fullName'])
  expect(labels('select * from orders as x join users y on y.| = x.user_id')).toEqual(['id', 'email', 'fullName'])
})

test('puts the columns of the tables spoken of first, and quotes what needs it', () => {
  const found = at('select 1; select f| from users where id = 1')!
  expect(found.options.slice(0, 3)).toEqual([
    { label: 'id', detail: 'users', kind: 'column', apply: 'id' },
    { label: 'email', detail: 'users', kind: 'column', apply: 'email' },
    { label: 'fullName', detail: 'users', kind: 'column', apply: '"fullName"' },
  ])
  expect(found.options.map((o) => o.label)).toContain('group by')
  expect(labels('SEL|')).toContain('SELECT')
})

test('offers nothing inside a text or a comment, or where nothing is typed', () => {
  expect(at("select * from users where email = 'from |")).toBeNull()
  expect(at('-- from |')).toBeNull()
  expect(at('select |')).toBeNull()
})

test('offers collections, what they can do, and Redis commands', () => {
  const table = (schema: string, name: string) => ({ schema, name }) as DBTable
  const tables = [table('app', 'articles'), table('app', 'a.b'), table('other', 'x')]
  expect(suggestMongo('db.a', 4, tables, 'app')?.options.slice(0, 2)).toEqual([
    { label: 'articles', kind: 'table', apply: 'articles' },
    { label: 'a.b', kind: 'table', apply: 'getCollection("a.b")' },
  ])
  expect(suggestMongo('db.articles.fi', 14, tables, 'app')?.options[0].label).toBe('find()')
  expect(suggestMongo('db.articles.find({ a: 1 }).s', 28, tables, 'app')?.options[0].label).toBe('sort()')
  expect(suggestRedis('hg', 2)?.options.find((o) => o.label === 'HGETALL')).toEqual({ label: 'HGETALL', detail: 'key', kind: 'word', apply: 'HGETALL ' })
  expect(suggestRedis('GET us', 6)).toBeNull()
})

test('has nothing more to offer for a whole word, unless a longer one begins with it or it needs quotes', () => {
  const options = [...at('select f| from users')!.options, { label: 'orders_old', kind: 'table' as const }]
  expect(isWhole('users', options)).toBe(true)
  expect(isWhole('DESC', options)).toBe(true)
  expect(isWhole('user', options)).toBe(false)
  expect(isWhole('orders', options)).toBe(false)
  expect(isWhole('fullName', options)).toBe(false)
  expect(isWhole('', options)).toBe(false)
  expect(isWhole('HGETALL', suggestRedis('HGETALL', 7)!.options)).toBe(true)
  expect(isWhole('GET', suggestRedis('GET', 3)!.options)).toBe(false)
})
