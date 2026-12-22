import { describe, expect, it } from 'vitest'
import type { ComposeService } from '@/lib/types'
import { becomes, cardLine, nameOf } from './composeText'

const service = (more: Partial<ComposeService>): ComposeService => ({ name: 'web', slug: 'web', image: 'nginx:1.27', managed: false, public: '', variables: {}, ...more })
const without = (...what: Array<[string, string?]>) => service({ notCarried: what.map(([w, why]) => ({ what: w, why: why ?? '' })) })

describe('nameOf', () => {
  it.each([
    [{ name: 'db', slug: 'db' }, 'db'],
    [{ name: 'my_app', slug: 'my-app' }, 'my_app'],
    [{ name: 'db', slug: 'db-2' }, 'db-2'],
    [{ name: 'web2', slug: 'web2-2' }, 'web2-2'],
    [{ name: 'worker_2', slug: 'worker-2' }, 'worker_2'],
    [{ name: 'web', slug: 'web', title: 'Shop' }, 'Shop'],
    [{ name: 'minio', slug: 'minio', managed: true, database: 'bucket' }, 'Bucket'],
  ])('%o is called %s', (s, name) => expect(nameOf(service(s))).toBe(name))
})

describe('becomes', () => {
  it('names what runs', () => {
    expect(becomes(service({}))).toBe('nginx:1.27')
    expect(becomes(service({ database: 'postgres', version: '17', managed: true }))).toBe('PostgreSQL 17')
    expect(becomes(service({ database: 'bucket', managed: true }))).toBe('Bucket')
    // Switched off, a database is the file's own image again.
    expect(becomes(service({ image: 'postgres:17', database: 'postgres', version: '17' }))).toBe('postgres:17')
  })
})

describe('cardLine', () => {
  it.each<[string, ComposeService, string, boolean]>([
    ['nothing to see to', service({}), 'nginx:1.27', false],
    ['only what Servera does itself', without(['container_name'], ['routing labels'], ['healthcheck']), 'nginx:1.27', false],
    ['a build', service({ build: { context: './web' }, image: '', notCarried: [{ what: 'build: ./web', why: '' }] }), 'Needs its repository', true],
    ['an image nobody has', without(['image nginx:nope', 'its registry does not have it'], ['port 8443']), 'Image not found', true],
    ['a second port', without(['container_name'], ['port 8443']), 'Port 8443 stays behind', true],
    ['a file', without(['file ./config/nginx.conf']), 'nginx.conf stays behind', true],
    ['an env file', without(['env_file']), 'env_file stays behind', true],
    ['devices', without(['devices']), 'Devices stay behind', true],
    ['the Docker socket', without(['the Docker socket']), 'The Docker socket stays behind', true],
    ['several', without(['env_file'], ['port 53/udp'], ['the Docker socket']), '3 things stay behind', true],
    ['a directory of settings', without(['host directory ./conf.d', "a host's directories are not given to services; /etc/nginx/conf.d gets a volume instead"]), 'conf.d stays behind', true],
    ['a directory of data', without(['host directory ./data', "a host's directories are not given to services; /var/lib/data gets a volume instead"]), 'nginx:1.27', false],
  ])('%s', (_name, s, text, warn) => {
    expect(cardLine(s)).toEqual(warn ? { text, warn } : { text })
  })
})
