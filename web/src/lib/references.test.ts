import { describe, expect, test } from 'vitest'
import {
  alike,
  insertReference,
  missing,
  rankCandidates,
  referenceAtCaret,
  referenceCandidates, scopeService,
  repair,
  splitReferences,
  suits,
  wholeReference,
  withNames,
} from './references'
import type { ReferenceScope, References } from './types'

const service = (id: string, name: string, slug: string, own: string[], provided: string[] = ['SERVERA_PRIVATE_DOMAIN'], template = ''): ReferenceScope => ({
  id,
  name,
  slug,
  kind: template ? 'database' : 'app',
  template,
  icon: '',
  sourceType: '',
  own,
  provided,
})

const refs: References = {
  shared: ['LOG_LEVEL'],
  services: [
    service('api', 'api', 'api', ['DATABASE_URL', 'JWT_SECRET']),
    service('pg', 'Postgres', 'postgres', ['DATABASE_URL', 'POSTGRES_PASSWORD', 'PGHOST'], ['SERVERA_PRIVATE_DOMAIN'], 'postgres'),
    service('mail', 'api.example.com', 'api-example-com', ['URL']),
  ],
}

const lead = (value: string, self?: string) => splitReferences(value).flatMap((p) => (p.ref ? [missing(refs, self, p.ref)] : []))

describe('reading', () => {
  test('splits a value into its text and its references', () => {
    expect(splitReferences('http://${{ api.SERVERA_PRIVATE_DOMAIN }}:3000')).toEqual([
      { text: 'http://', at: 0 },
      { text: '${{ api.SERVERA_PRIVATE_DOMAIN }}', at: 7, ref: { scope: 'api', key: 'SERVERA_PRIVATE_DOMAIN' } },
      { text: ':3000', at: 40 },
    ])
    expect(splitReferences('plain')).toEqual([{ text: 'plain', at: 0 }])
    expect(splitReferences('')).toEqual([])
  })

  test('reads a quoted service name, as Railway writes one with dots', () => {
    expect(wholeReference('${{"api.example.com".URL}}')).toEqual({ scope: 'api.example.com', key: 'URL' })
    expect(wholeReference("${{ 'My App'.URL }}")).toEqual({ scope: 'My App', key: 'URL' })
  })

  test('knows a value that is one reference and nothing else', () => {
    expect(wholeReference(' ${{Postgres.DATABASE_URL}} ')).toEqual({ scope: 'Postgres', key: 'DATABASE_URL' })
    expect(wholeReference('${{A}}${{B}}')).toBeNull()
    expect(wholeReference('x${{A}}')).toBeNull()
    expect(wholeReference('text')).toBeNull()
  })
})

describe('what leads nowhere', () => {
  test('a service answers to its name and its slug, in any case; a variable to its exact name', () => {
    expect(lead('${{Postgres.DATABASE_URL}} ${{postgres.DATABASE_URL}} ${{POSTGRES.PGHOST}}', 'api')).toEqual([null, null, null])
    expect(lead('${{Postgres.database_url}}', 'api')).toEqual(['variable'])
    expect(lead('${{"api.example.com".URL}} ${{api-example-com.URL}}', 'api')).toEqual([null, null])
  })

  test('a service may name itself, as templates do', () => {
    expect(lead('${{postgres.POSTGRES_PASSWORD}}', 'pg')).toEqual([null])
  })

  test('a name alone is the service’s own or one Servera provides, not a shared one', () => {
    expect(lead('${{JWT_SECRET}} ${{SERVERA_PRIVATE_DOMAIN}} ${{LOG_LEVEL}}', 'api')).toEqual([null, null, 'variable'])
    expect(lead('${{shared.LOG_LEVEL}} ${{Shared.LOG_LEVEL}} ${{shared.GONE}}', 'api')).toEqual([null, null, 'variable'])
  })

  test('in a shared value a name alone belongs to whichever service uses it', () => {
    expect(lead('${{JWT_SECRET}} ${{Mongo.URL}}')).toEqual([null, 'service'])
  })

  test('follows the list in view before the server has answered again', () => {
    const now = withNames(refs, 'api', ['NEW'])
    expect(missing(now, 'api', { scope: '', key: 'NEW' })).toBeNull()
    expect(missing(now, 'api', { scope: '', key: 'JWT_SECRET' })).toBe('variable')
    expect(missing(withNames(refs, undefined, ['REGION']), 'api', { scope: 'shared', key: 'REGION' })).toBeNull()
  })
})

describe('what it most likely meant', () => {
  const meant = (path: string, self?: string) => {
    const r = wholeReference(`\${{${path}}}`)!
    return repair(refs, referenceCandidates(refs, self), r)
  }

  test('the same variable of a service with a name close to it, and of no other', () => {
    expect(meant('Postgress.DATABASE_URL', 'api')).toBe('Postgres.DATABASE_URL')
    expect(meant('Database.PGHOST', 'api')).toBeNull()
    expect(meant('Mongo.MONGO_URL', 'api')).toBeNull()
  })

  test('a variable of that service with a name close to it', () => {
    expect(meant('Postgres.DATABSE_URL', 'api')).toBe('Postgres.DATABASE_URL')
    expect(meant('shared.LOGLEVEL', 'api')).toBe('shared.LOG_LEVEL')
    expect(meant('JWT_SECRT', 'api')).toBe('JWT_SECRET')
    expect(meant('Postgres.STRIPE_KEY', 'api')).toBeNull()
  })

  test('tells names that are alike from names that are not', () => {
    expect(alike('DATABASE_URL', 'database-url')).toBe(1)
    expect(alike('POSTGRES_PASSWORD', 'POSTGRES_PASWORD')).toBeGreaterThan(0.8)
    expect(alike('REDIS_URL', 'STRIPE_KEY')).toBeLessThan(0.3)
    expect(alike('', 'A')).toBe(0)
  })
})

describe('what to offer', () => {
  test('names a service by its slug where its name cannot be written or is not the only one', () => {
    const paths = referenceCandidates(refs, 'api').map((c) => c.path)
    expect(paths).toContain('Postgres.DATABASE_URL')
    expect(paths).toContain('api-example-com.URL')
    // Postgres was renamed to main and keeps its slug; a new Postgres was made since.
    const twins: References = { shared: [], services: [service('1', 'main', 'postgres', ['A'], []), service('2', 'Postgres', 'postgres-2', ['A'], [])] }
    expect(referenceCandidates(twins).map((c) => c.path)).toEqual(['main.A', 'Postgres.A'])
    expect(scopeService(twins, 'postgres')?.id).toBe('2')
    expect(scopeService(twins, 'postgres-2')?.id).toBe('2')
    // A new service took the slug that is another one's name: that one is written by its slug.
    const taken: References = { shared: [], services: [service('1', 'api', 'backend', ['A'], []), service('2', 'API!', 'api', ['A'], [])] }
    expect(referenceCandidates(taken).map((c) => c.path)).toEqual(['backend.A', 'API!.A'])
  })

  test('never offers a variable to itself', () => {
    expect(referenceCandidates(refs, 'api', 'JWT_SECRET').map((c) => c.path)).not.toContain('JWT_SECRET')
    expect(referenceCandidates(refs, undefined, 'LOG_LEVEL').map((c) => c.path)).not.toContain('shared.LOG_LEVEL')
    expect(referenceCandidates(refs, 'api', 'LOG_LEVEL').map((c) => c.path)).toContain('shared.LOG_LEVEL')
  })

  const first = (query: string, name = '', except?: string) => rankCandidates(query, referenceCandidates(refs, 'api', except), name)[0]?.path

  test('starts with what suits the variable’s name', () => {
    expect(first('', 'DATABASE_URL', 'DATABASE_URL')).toBe('Postgres.DATABASE_URL')
    expect(first('', 'PG_HOST')).toBe('Postgres.PGHOST')
    expect(first('', 'POSTGRES_HOST')).toMatch(/^Postgres\./)
    expect(first('', 'LOG_LEVEL')).toBe('shared.LOG_LEVEL')
  })

  test('goes on with what others are most often led to, Servera’s own facts last', () => {
    const offered = rankCandidates('', referenceCandidates(refs, 'api'), 'SOMETHING_ELSE').map((c) => c.path)
    expect(offered).toEqual([
      'Postgres.DATABASE_URL',
      'api-example-com.SERVERA_PRIVATE_DOMAIN',
      'shared.LOG_LEVEL',
      'api-example-com.URL',
      'Postgres.PGHOST',
      'Postgres.POSTGRES_PASSWORD',
      'DATABASE_URL',
      'JWT_SECRET',
      'Postgres.SERVERA_PRIVATE_DOMAIN',
      'SERVERA_PRIVATE_DOMAIN',
    ])
    expect(first('postgres')).toBe('Postgres.DATABASE_URL')
  })

  test('offers a bucket’s keys as what it is reached by, first where a name ends in one', () => {
    const uploads = { ...service('files', 'uploads', 'uploads', [], ['ACCESS_KEY_ID', 'BUCKET', 'ENDPOINT', 'REGION', 'SECRET_ACCESS_KEY', 'SERVERA_BUCKET_NAME', 'SERVERA_PRIVATE_DOMAIN']), kind: 'bucket' }
    const all = referenceCandidates({ shared: ['REGION'], services: [...refs.services, uploads] }, 'api')
    const offered = (name: string) => rankCandidates('', all, name).map((c) => c.path)
    expect(offered('SOMETHING_ELSE').slice(0, 7)).toEqual([
      'Postgres.DATABASE_URL',
      'api-example-com.SERVERA_PRIVATE_DOMAIN',
      'uploads.ACCESS_KEY_ID',
      'uploads.BUCKET',
      'uploads.ENDPOINT',
      'uploads.REGION',
      'uploads.SECRET_ACCESS_KEY',
    ])
    expect(offered('AWS_ACCESS_KEY_ID')[0]).toBe('uploads.ACCESS_KEY_ID')
    expect(offered('S3_BUCKET')[0]).toBe('uploads.BUCKET')
    expect(offered('AWS_REGION').slice(0, 2)).toEqual(['uploads.REGION', 'shared.REGION'])
  })

  test('finds a service or a variable from a few of its letters', () => {
    expect(first('pgs')).toMatch(/^Postgres\./)
    expect(first('pghost')).toBe('Postgres.PGHOST')
    expect(first('log')).toBe('shared.LOG_LEVEL')
    expect(first('postgres.pass')).toBe('Postgres.POSTGRES_PASSWORD')
    expect(first('zzz')).toBeUndefined()
    expect(first('pgs', 'DATABASE_URL')).toBe('Postgres.DATABASE_URL')
  })

  test('says how well a name fits by the words in it', () => {
    const c = (path: string) => referenceCandidates(refs, 'api').find((x) => x.path === path)!
    expect(suits('', c('Postgres.PGHOST'))).toBe(0)
    expect(suits('DATABASE_URL', c('Postgres.DATABASE_URL'))).toBeGreaterThan(suits('DATABASE_HOST', c('Postgres.DATABASE_URL')))
    expect(suits('STRIPE_KEY', c('Postgres.PGHOST'))).toBe(0)
  })
})

describe('the reference at the caret', () => {
  const at = (text: string, after = '') => referenceAtCaret(text + after, text.length)

  test('starts with a $ and ends with the word', () => {
    expect(at('$')).toEqual({ start: 0, end: 1, query: '' })
    expect(at('http://$ap')).toEqual({ start: 7, end: 10, query: 'ap' })
    expect(at('$post ')).toBeNull()
    expect(at('text')).toBeNull()
  })

  test('is not every $ in a password', () => {
    expect(at('pa$sword')).toBeNull()
    expect(at('$$')).toBeNull()
  })

  test('inside braces it holds whatever a service may be called', () => {
    expect(at('${{My App.UR')).toEqual({ start: 0, end: 12, query: 'My App.UR' })
    expect(at('a ${{ ')).toEqual({ start: 2, end: 6, query: '' })
    expect(at('${{A}} and')).toBeNull()
    expect(at('${{A}}')).toBeNull()
  })

  test('takes the rest of a reference it stands in, and nothing after it', () => {
    expect(at('${{Post', 'gres.PGHOST}}/x')).toEqual({ start: 0, end: 20, query: 'Post' })
    expect(at('${{pg', '}}')).toEqual({ start: 0, end: 7, query: 'pg' })
    expect(at('${{pg', ' and ${{B}}')).toEqual({ start: 0, end: 5, query: 'pg' })
  })

  test('is written in place of what was typed', () => {
    expect(insertReference('$pg', 0, 3, 'Postgres.PGHOST')).toEqual({ text: '${{Postgres.PGHOST}}', caret: 20 })
    expect(insertReference('a ${{pg}} b', 2, 9, 'X.Y')).toEqual({ text: 'a ${{X.Y}} b', caret: 10 })
  })
})
