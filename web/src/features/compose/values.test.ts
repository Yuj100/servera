import { describe, expect, it } from 'vitest'
import type { ComposeVariable } from '@/lib/types'
import { answers, linkIn, madeHere, unanswered } from './values'

const secret = (name: string): ComposeVariable => ({ name, required: true, secret: true, usedBy: ['web'] })
const plain = (name: string, fallback?: string): ComposeVariable => ({ name, default: fallback, required: fallback === undefined, usedBy: ['web'] })

describe('madeHere', () => {
  it.each(['DB_PASSWORD', 'POSTGRES_PASSWORD', 'JWT_SECRET', 'SECRET_KEY_BASE', 'APP_KEY', 'MINIO_ROOT_PASSWORD', 'ADMIN_TOKEN', 'MAILU_SECRET_KEY', 'db_pass'])('%s', (name) => {
    expect(madeHere(secret(name))).toBe(true)
  })
  it.each(['OPENAI_API_KEY', 'STRIPE_SECRET_KEY', 'SMTP_PASSWORD', 'GOOGLE_CLIENT_SECRET', 'AWS_SECRET_ACCESS_KEY', 'NPM_TOKEN', 'BOT_TOKEN', 'VAPID_PRIVATE_KEY', 'LICENSE_KEY'])('not %s', (name) => {
    expect(madeHere(secret(name))).toBe(false)
  })
  it('never a plain one, nor one the file has a default for', () => {
    expect(madeHere(plain('HOSTNAME'))).toBe(false)
    expect(madeHere({ ...secret('DB_PASSWORD'), required: false, default: 'x' })).toBe(false)
  })
})

it('asks for what is neither typed, made here nor in the file', () => {
  const all = [secret('DB_PASSWORD'), secret('OPENAI_API_KEY'), plain('DOMAIN'), plain('TZ', 'UTC')]
  expect(unanswered(all, {}).map((v) => v.name)).toEqual(['OPENAI_API_KEY', 'DOMAIN'])
  expect(unanswered(all, { DOMAIN: 'example.com', OPENAI_API_KEY: '  ' }).map((v) => v.name)).toEqual(['OPENAI_API_KEY'])
})

it('keeps what was typed and makes the rest', () => {
  const all = [secret('DB_PASSWORD'), secret('JWT_SECRET'), plain('TZ', 'UTC')]
  const got = answers(all, { JWT_SECRET: 'mine', TZ: '' })
  expect(got.JWT_SECRET).toBe('mine')
  expect(got.DB_PASSWORD).toMatch(/^[A-Za-z2-9]{32}$/)
  expect(got).not.toHaveProperty('TZ')
})

it('takes an address only when it stands alone', () => {
  expect(linkIn(' https://github.com/docker/awesome-compose/blob/master/x/compose.yaml\n')).toBe('https://github.com/docker/awesome-compose/blob/master/x/compose.yaml')
  expect(linkIn('services:\n  web:\n    image: nginx # https://example.com')).toBeUndefined()
  expect(linkIn('')).toBeUndefined()
})
