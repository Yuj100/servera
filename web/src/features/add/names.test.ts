import { expect, it } from 'vitest'
import { codeName, freeName, imageName, randomName } from './names'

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
