import { describe, expect, it } from 'vitest'
import type { GitConnection, GitHubStatus, RegistryCredential } from '@/lib/types'
import { mayUse, registryLogo, registryName, serverAddress, sourcesOf, typedRegistry, typedServer, withAccount } from './sources'

const app = { name: 'Servera example', owner: 'acme', slug: 'servera', htmlUrl: '', permissionsUrl: '', advancedUrl: '', public: true }
const status = (o: Partial<GitHubStatus> = {}): GitHubStatus => ({ configured: true, app, publicUrl: 'https://servera.example.com', webhooks: true, installations: [], ...o })
const installation = (id: number, account: string, o = {}) => ({ id, account, accountType: 'Organization', approved: true, htmlUrl: '', repositorySelection: 'all', ...o })
const server = (o: Partial<GitConnection> = {}): GitConnection => ({ id: 's1', name: 'git.example.com', kind: 'gitea', account: 'deploy', baseUrl: 'https://git.example.com/', insecure: false, createdAt: '', ...o })
const registry = (o: Partial<RegistryCredential> = {}): RegistryCredential => ({ id: 'r1', registry: 'docker.io', username: 'bot', usedBy: 0, createdAt: '', updatedAt: '', ...o })

describe('sourcesOf', () => {
  it('puts every kind of account in one list', () => {
    const list = sourcesOf(status({ installations: [installation(1, 'Acme')] }), [server({ flavor: 'forgejo' })], [registry()])
    expect(list.map((s) => [s.logo, s.name, s.where])).toEqual([
      ['github', 'Acme', 'GitHub'],
      ['forgejo', 'deploy', 'git.example.com'],
      ['docker', 'bot', 'Docker Hub'],
    ])
    expect(list.map((s) => s.account)).toEqual(['acme', 'gitea:s1', undefined])
    expect(list.every((s) => !s.trouble)).toBe(true)
  })
  it('is empty before anything is connected, and for a member, who is told only that GitHub is', () => {
    expect(sourcesOf(undefined, [], [])).toEqual([])
    expect(sourcesOf(status({ configured: false, app: undefined }), [], [])).toEqual([])
    expect(sourcesOf({ configured: true, publicUrl: '', webhooks: true }, [], [])).toEqual([])
  })
  it('shows the app itself only while it has no account, or an error', () => {
    expect(sourcesOf(status(), [], [])).toMatchObject([{ id: 'github', name: 'Servera example', trouble: { tone: 'warning' } }])
    const broken = sourcesOf(status({ error: 'The app was deleted.', installations: [installation(1, 'acme')] }), [], [])
    expect(broken.map((s) => s.trouble?.text)).toEqual(['The app was deleted.', undefined])
  })
  it('says what holds an account up', () => {
    const list = sourcesOf(
      status({ staticToken: true, installations: [installation(1, 'a', { approved: false, missingPermissions: ['checks'] }), installation(2, 'b', { missingPermissions: ['checks'] })] }),
      [server({ hookError: 'the token cannot add webhooks to acme/web' })],
      [],
    )
    expect(list.map((s) => s.trouble?.text)).toEqual([
      'Installed the app by itself, so it waits for your approval',
      'The app cannot show deployments on GitHub yet',
      undefined,
      'The token cannot add webhooks to acme/web. New commits are found within 30 seconds.',
    ])
    // A repository keeps its name as it is written.
    expect(sourcesOf(undefined, [server({ hookError: 'acme/web was not found.' })], [])[0].trouble?.text).toMatch(/^acme\/web was not found\. New/)
  })
})

it('names servers and registries as people do', () => {
  expect(serverAddress('https://gitlab.com')).toBe('gitlab.com')
  expect(serverAddress('http://192.168.1.20:3000/')).toBe('http://192.168.1.20:3000')
  expect(registryName('docker.io')).toBe('Docker Hub')
  expect(registryName('ghcr.io/acme')).toBe('ghcr.io/acme')
  expect(registryLogo('ghcr.io/acme')).toBe('github')
  expect(registryLogo('registry.example.com:5000')).toBe('registry')
  expect(typedRegistry(' https://GHCR.io/Acme/ ')).toBe('ghcr.io/acme')
  expect([' git.acme.dev/ ', 'HTTP://192.168.1.20:3000/', 'https://example.com/gitlab', ' '].map(typedServer)).toEqual(['https://git.acme.dev', 'http://192.168.1.20:3000', 'https://example.com/gitlab', ''])
})

describe('withAccount', () => {
  const every = ['acme', 'other', 'gitlab:1']
  it('adds and takes away one account', () => {
    expect(withAccount(['acme'], every, 'other', true)).toEqual(['acme', 'other'])
    expect(withAccount(['acme', 'other'], every, 'acme', false)).toEqual(['other'])
    expect(withAccount(['acme'], every, 'acme', true)).toEqual(['acme'])
  })
  it('names the rest when one is taken from every account', () => {
    expect(withAccount(['*'], every, 'acme', false)).toEqual(['other', 'gitlab:1'])
    expect(withAccount(['*'], every, 'acme', true)).toEqual(['*'])
    expect(mayUse(['*'], 'new')).toBe(true)
    expect(mayUse(['acme'], 'other')).toBe(false)
  })
})
