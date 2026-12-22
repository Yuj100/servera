import { describe, expect, it } from 'vitest'
import { understand } from './understand'

const repo = (name: string, more = {}) => ({ is: 'repo', repo: name, ...more })
const image = (name: string) => ({ is: 'image', image: name })

describe('a repository', () => {
  it.each([
    'https://github.com/acme/shop',
    'https://github.com/acme/shop/',
    'https://github.com/acme/shop.git',
    'http://www.github.com/acme/shop',
    'github.com/acme/shop',
    'https://github.com/acme/shop/issues/12',
    'https://github.com/acme/shop/blob/main/README.md',
    'https://github.com/acme/shop?tab=readme-ov-file#install',
    'git@github.com:acme/shop.git',
    'ssh://git@github.com/acme/shop.git',
    'git clone https://github.com/acme/shop.git',
    '$ git clone --depth 1 https://github.com/acme/shop.git my-shop',
    'gh repo clone acme/shop',
  ])('%s', (text) => expect(understand(text)).toContainEqual(repo('acme/shop')))

  it('keeps the branch and the folder its page is open on', () => {
    expect(understand('https://github.com/acme/shop/tree/next')).toEqual([repo('acme/shop', { branch: 'next' })])
    expect(understand('https://github.com/acme/shop/tree/main/apps/web')).toEqual([repo('acme/shop', { branch: 'main', rootDir: 'apps/web' })])
    expect(understand('https://gitlab.com/acme/platform/api/-/tree/main/cmd')).toEqual([repo('https://gitlab.com/acme/platform/api', { branch: 'main', rootDir: 'cmd' })])
    expect(understand('https://codeberg.org/acme/shop/src/branch/main/web')).toEqual([repo('https://codeberg.org/acme/shop', { branch: 'main', rootDir: 'web' })])
  })

  it('is one on any Git server', () => {
    expect(understand('https://git.example.com/ops/runbooks.git')).toEqual([repo('https://git.example.com/ops/runbooks')])
    expect(understand('http://gitea.lan:3000/ops/runbooks')).toEqual([repo('http://gitea.lan:3000/ops/runbooks')])
    expect(understand('gitlab.com/acme/api')).toEqual([repo('https://gitlab.com/acme/api')])
    expect(understand('git@gitlab.com:acme/platform/api.git')).toEqual([repo('https://gitlab.com/acme/platform/api')])
  })

  it('may also be an image when only owner and name are given', () => {
    expect(understand('traefik/whoami')).toEqual([repo('traefik/whoami'), image('traefik/whoami')])
    expect(understand('Acme/Shop')).toEqual([repo('Acme/Shop')])
  })
})

describe('an image', () => {
  it.each(['nginx:1.27', 'ghcr.io/acme/api:latest', 'registry.lan:5000/acme/api', 'traefik/whoami:v1.10', `nginx@sha256:${'a'.repeat(64)}`, 'quay.io/acme/api'])('%s', (text) =>
    expect(understand(text)).toEqual([image(text)]),
  )

  it('is understood from its page and from the command that pulls it', () => {
    expect(understand('https://hub.docker.com/_/nginx')).toEqual([image('nginx')])
    expect(understand('https://hub.docker.com/r/traefik/whoami/tags')).toEqual([image('traefik/whoami')])
    expect(understand('https://quay.io/repository/acme/api')).toEqual([image('quay.io/acme/api')])
    expect(understand('docker pull nginx:1.27')).toEqual([image('nginx:1.27')])
    expect(understand('$ docker pull --quiet nginx')).toEqual([image('nginx')])
  })
})

describe('a Compose file', () => {
  it('is known by its services, or by its address', () => {
    const file = 'name: shop\nservices:\n  web:\n    image: nginx\n'
    expect(understand(file)).toEqual([{ is: 'compose', content: file }])
    const url = 'https://github.com/acme/shop/blob/main/compose.yaml'
    expect(understand(url)).toEqual([{ is: 'compose', url }])
    expect(understand('https://example.com/docker-compose.yml')).toEqual([{ is: 'compose', url: 'https://example.com/docker-compose.yml' }])
  })
})

it('leaves words, sentences and other text to the search', () => {
  for (const text of ['', '  ', 'wordpress', 'postgres 16', 'a blog with comments', 'https://github.com/acme', 'line one\nline two', 'https://hub.docker.com/']) {
    expect(understand(text)).toEqual([])
  }
})
