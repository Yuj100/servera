import { expect, test } from 'vitest'
import { readCatalog } from './catalog'

test("reads columns, choices and references from the catalog's rows", () => {
  const c = readCatalog([
    ['choice', 'order_status', 'open', '', ''],
    ['choice', 'order_status', 'paid', '', ''],
    ['column', 'public.orders', 'id', '', ''],
    ['column', 'public.orders', 'user_id', '', ''],
    ['ref', 'public.orders', 'user_id', 'public.users', 'id'],
    ['ref', 'public.orders', 'broken', null, null],
  ])
  expect(c.columns.get('public.orders')).toEqual(['id', 'user_id'])
  expect(c.choices.get('order_status')).toEqual(['open', 'paid'])
  expect(c.refs.get('public.orders.user_id')).toEqual({ table: 'public.users', column: 'id' })
  expect(c.refs.size).toBe(1)
})
