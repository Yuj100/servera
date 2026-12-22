import { expect, test } from 'vitest'
import type { Service, ServiceVariables } from '@/lib/types'
import { aroundPassword, waysTo } from './connection'

const service = (template: string, p: Partial<Service> = {}) => ({ template, name: 'shop-db', slug: 'shop-db', ...p }) as Service
const vars = (resolved: Record<string, string>) => ({ resolved }) as ServiceVariables
const PG = { POSTGRES_USER: 'shop', POSTGRES_PASSWORD: 'secret', POSTGRES_DB: 'app', DATABASE_URL: 'postgresql://shop:secret@shop-db.servera.internal:5432/app' }

test('tells how a database is reached from its variables', () => {
  expect(waysTo(service('postgres'), vars(PG))).toEqual([
    { id: 'private', url: PG.DATABASE_URL, reference: '${{shop-db.DATABASE_URL}}', host: 'shop-db.servera.internal', port: '5432', user: 'shop', password: 'secret', database: 'app' },
  ])
})

test('has a way for the pooler and one for the internet while they are on', () => {
  const ways = waysTo(
    service('postgres'),
    vars({
      ...PG,
      DATABASE_POOL_URL: 'postgresql://shop:secret@shop-db-pool.servera.internal:6432/app',
      DATABASE_PUBLIC_URL: 'postgresql://shop:secret@db.example.com:21007/app',
      SERVERA_TCP_PROXY_DOMAIN: 'db.example.com',
      SERVERA_TCP_PROXY_PORT: '21007',
    }),
  )
  expect(ways.map((w) => [w.id, w.host, w.port, w.reference])).toEqual([
    ['private', 'shop-db.servera.internal', '5432', '${{shop-db.DATABASE_URL}}'],
    ['pooled', 'shop-db-pool.servera.internal', '6432', '${{shop-db.DATABASE_POOL_URL}}'],
    ['public', 'db.example.com', '21007', '${{shop-db.DATABASE_PUBLIC_URL}}'],
  ])
})

test('finds the pooler behind a password that is no part of a URL', () => {
  const [, pooled] = waysTo(service('postgres'), vars({ ...PG, DATABASE_POOL_URL: 'postgresql://shop:a/b@c#d@shop-db.servera.internal:6432/app' }))
  expect([pooled.host, pooled.port]).toEqual(['shop-db.servera.internal', '6432'])
})

test('writes the address of a standby, which has only its credentials', () => {
  const [way] = waysTo(service('postgres', { slug: 'shop-db-standby', standbyOf: 'x' }), vars({ POSTGRES_USER: 'shop', POSTGRES_PASSWORD: 'a@b', POSTGRES_DB: 'app' }))
  expect(way.url).toBe('postgresql://shop:a%40b@shop-db-standby.servera.internal:5432/app')
  expect(way.reference).toBeUndefined()
})

test('gives no address when the password is sealed, and nothing for a database it does not know', () => {
  expect(waysTo(service('mongo'), vars({ MONGO_INITDB_ROOT_USERNAME: 'root' }))).toEqual([
    { id: 'private', url: undefined, reference: '${{shop-db.MONGO_URL}}', host: 'shop-db.servera.internal', port: '27017', user: 'root', password: undefined, database: undefined },
  ])
  expect(waysTo(service('valkey'), vars({ REDIS_PASSWORD: 'x' }))[0]).toMatchObject({ user: 'default', port: '6379' })
  expect(waysTo(service('clickhouse'), vars({}))).toEqual([])
})

test('leaves the password out', () => {
  expect(aroundPassword('postgresql://postgres:se@cret@shop-db.servera.internal:5432/app')).toEqual(['postgresql://postgres:', '@shop-db.servera.internal:5432/app'])
  expect(aroundPassword('mongodb://content.servera.internal:27017')).toBeUndefined()
})
