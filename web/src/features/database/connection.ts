// How a database is reached: each way there is, from its own variables.
import type { Service, ServiceVariables } from '@/lib/types'

interface Kind {
  scheme: string
  port: number
  user: string
  /** The variables that hold each part, as the images name them. */
  userKey?: string
  passwordKey: string
  databaseKey?: string
  /** What the names of its connection variables start with. */
  prefix: string
}

const mysql: Kind = { scheme: 'mysql', port: 3306, user: 'root', passwordKey: 'MYSQL_ROOT_PASSWORD', databaseKey: 'MYSQL_DATABASE', prefix: 'MYSQL' }
const redis: Kind = { scheme: 'redis', port: 6379, user: 'default', passwordKey: 'REDIS_PASSWORD', prefix: 'REDIS' }

const KINDS: Record<string, Kind | undefined> = {
  postgres: { scheme: 'postgresql', port: 5432, user: 'postgres', userKey: 'POSTGRES_USER', passwordKey: 'POSTGRES_PASSWORD', databaseKey: 'POSTGRES_DB', prefix: 'DATABASE' },
  mysql,
  mariadb: mysql,
  redis,
  valkey: redis,
  mongo: { scheme: 'mongodb', port: 27017, user: 'mongo', userKey: 'MONGO_INITDB_ROOT_USERNAME', passwordKey: 'MONGO_INITDB_ROOT_PASSWORD', prefix: 'MONGO' },
}

/** Whether Servera knows how this one is reached. */
export const isKnown = (service: Service): boolean => !!KINDS[service.template ?? '']

export const privateHost = (service: Service): string => `${service.slug}.servera.internal`

export interface Way {
  /** From inside Servera, through its pooler, or from the internet. */
  id: 'private' | 'pooled' | 'public'
  /** Not when the password is sealed: Servera does not give it out then. */
  url?: string
  /** What the variables of another service say to get it. A standby has none. */
  reference?: string
  host: string
  port: string
  user: string
  password?: string
  database?: string
}

/** The ways that are open now, the private one first; none for a database Servera does not know. */
export function waysTo(service: Service, { resolved: v }: ServiceVariables): Way[] {
  const kind = KINDS[service.template ?? '']
  if (!kind) return []
  const user = (kind.userKey && v[kind.userKey]) || kind.user
  const password = v[kind.passwordKey]
  const database = kind.databaseKey && v[kind.databaseKey]
  const way = (id: Way['id'], name: string, host: string, port: string): Way => ({
    id,
    url: v[name],
    reference: v[name] || !service.standbyOf ? `\${{${service.name}.${name}}}` : undefined,
    host,
    port,
    user,
    password,
    database,
  })
  const own = way('private', `${kind.prefix}_URL`, privateHost(service), String(kind.port))
  // A standby has the database's credentials and no address of its own among its variables.
  if (!own.url && password) own.url = `${kind.scheme}://${encodeURIComponent(user)}:${encodeURIComponent(password)}@${own.host}:${own.port}${database ? `/${database}` : ''}`
  const ways = [own]
  const pooled = v[`${kind.prefix}_POOL_URL`]
  // Not read as a URL: the password stands in it as it is, with whatever it holds.
  const at = /@([^@:/]+):(\d+)(?:\/[^@]*)?$/.exec(pooled ?? '')
  if (at) ways.push(way('pooled', `${kind.prefix}_POOL_URL`, at[1], at[2]))
  if (v.SERVERA_TCP_PROXY_DOMAIN && v.SERVERA_TCP_PROXY_PORT) ways.push(way('public', `${kind.prefix}_PUBLIC_URL`, v.SERVERA_TCP_PROXY_DOMAIN, v.SERVERA_TCP_PROXY_PORT))
  return ways
}

/** A connection string without its password: what stands before it and after it. */
export function aroundPassword(url: string): [string, string] | undefined {
  // The password may hold an @ of its own; the last one ends it.
  const m = /^(\w+:\/\/[^:@/]*:)(.+)(@[^@]*)$/.exec(url)
  return m ? [m[1], m[3]] : undefined
}
