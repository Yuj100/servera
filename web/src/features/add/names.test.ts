import { expect, it } from 'vitest'
import { codeName, freeName, hostName, imageName, randomName } from './names'

it('names what is added after what it is', () => {
  expect(codeName({ repo: 'acme/shop' })).toBe('shop')
  expect(codeName({ repo: 'https://gitlab.com/acme/ops/collector.git' })).toBe('collector')
  expect(codeName({ repo: 'acme/platform', rootDir: 'apps/web' })).toBe('web')
  expect(imageName('nginx')).toBe('nginx')
  expect(imageName('ghcr.io/acme/web:1.2')).toBe('web')
  expect(imageName('localhost:5000/web@sha256:0123')).toBe('web')
  expect(randomName()).toMatch(/^[a-z]+-[a-z]+$/)
})

it('tells a second one from the first', () => {
  expect(freeName('api', ['web'])).toBe('api')
  expect(freeName('api', ['Api', 'api-2'])).toBe('api-3')
  expect(freeName('MySQL', ['MySQL'])).toBe('MySQL 2')
})

it('cuts a name to what the server takes', () => {
  const host = hostName('http://internal-my-load-balancer-1234567890.eu-central-1.elb.amazonaws.com/jobs')
  expect(host).toHaveLength(67)
  // The 64th letter is a dot. Neither that nor a hyphen is left at the cut, also before a number.
  const first = freeName(host, [])
  expect(first).toBe(host.slice(0, 63))
  expect(freeName(host, [first])).toBe(`${host.slice(0, 62)}-2`)
  expect(freeName(`${'a'.repeat(62)}.-example.com`, [])).toBe('a'.repeat(62))
  expect(freeName(`${'a'.repeat(61)}.example.com`, [`${'a'.repeat(61)}.ex`])).toBe(`${'a'.repeat(61)}-2`)
  expect(freeName('b'.repeat(64), Array.from({ length: 9 }, (_, i) => (i ? `${'b'.repeat(62)}-${i + 1}` : 'b'.repeat(64))))).toBe(`${'b'.repeat(61)}-10`)
  expect(hostName('https://example.com./jobs')).toBe('example.com')
})
