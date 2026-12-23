import { describe, expect, test } from 'vitest'
import type { ServiceConfig } from '@/lib/types'
import { normalize } from './normalize'

const config = (over: Partial<ServiceConfig>): ServiceConfig => ({
  source: { type: 'repo', repo: 'acme/api', autoDeploy: true },
  build: {},
  deploy: { resources: {} },
  networking: {},
  backup: {},
  ...over,
})

test('preserves database extensions and private network aliases when saving settings', () => {
  const database = config({
    source: { type: 'image', image: 'postgres:18', autoDeploy: false },
    networking: { port: 5432, aliases: ['railway-postgres'] },
    database: { extensions: ['pg_cron', 'vector'] },
  })
  expect(normalize(database)).toMatchObject({
    database: { extensions: ['pg_cron', 'vector'] },
    networking: { aliases: ['railway-postgres'] },
  })
})

describe('what belongs to a source stays with it', () => {
  const repo = { repo: 'acme/jobs', branch: 'main', rootDir: 'nightly', watchPaths: ['/nightly/**'], autoDeploy: true, waitForCI: true }

  test('a function whose files are in a repository keeps following it', () => {
    const source = { type: 'code' as const, runtime: 'bun' as const, ...repo }
    expect(normalize(config({ source })).source).toMatchObject(source)
  })

  test('an upload keeps its folder and how it is built', () => {
    const c = normalize(config({ source: { type: '', rootDir: 'web', autoDeploy: false }, build: { builder: 'static', staticDir: 'dist' } }))
    expect(c.source.rootDir).toBe('web')
    expect(c.build).toMatchObject({ builder: 'static', staticDir: 'dist' })
  })

  test('a request stays with a request, and goes with another source', () => {
    const request = { url: 'https://example.com', headers: ['X-Key: a'] }
    expect(normalize(config({ source: { type: 'http', request, autoDeploy: false } })).source.request).toEqual(request)
    expect(normalize(config({ source: { type: 'image', image: 'nginx', request, autoDeploy: false } })).source.request).toBeUndefined()
  })

  test('an image has nothing of a repository', () => {
    const c = normalize(config({ source: { type: 'image', image: 'ghcr.io/acme/api:1', ...repo }, build: { builder: 'dockerfile' } }))
    expect(c.source).toEqual({ type: 'image', image: 'ghcr.io/acme/api:1', autoDeploy: false })
    expect(c.build.builder).toBeUndefined()
  })
})

test('the time a new version gets is kept without a check of its own, looking at it afterwards is not', () => {
  const deploy = { healthcheckTimeout: 60, liveness: true, resources: {} }
  expect(normalize(config({ deploy: { ...deploy, healthcheckCommand: 'true' } })).deploy).toMatchObject({ healthcheckTimeout: 60, liveness: true })
  const none = normalize(config({ deploy })).deploy
  expect(none.healthcheckTimeout).toBe(60)
  expect(none.liveness).toBeUndefined()
})
