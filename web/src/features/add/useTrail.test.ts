import { expect, it } from 'vitest'
import type { Step } from './steps'
import { atRepositories, type Frame } from './useTrail'

const trail = (...steps: Step[]): Frame[] => steps.map((step) => ({ step, text: 'typed', left: 'row' }))
const start = { at: 'start' } as const
const connect = { at: 'connect' } as const

it('goes on with the repositories that were being looked for, once an account is connected', () => {
  const git = { at: 'git', use: { for: 'cron' } } as const
  const ways = atRepositories(trail(start, { at: 'cron' }, git, connect, { at: 'token', kind: 'gitlab', address: 'https://gitlab.com' }))
  expect(ways.map((f) => f.step)).toEqual([start, { at: 'cron' }, git])
  expect(ways[2]).toEqual({ step: git, text: '' })
})

it('goes to them also from a link that could not be read', () => {
  const repo = { repo: 'acme/secret' } as never
  expect(atRepositories(trail(start, { at: 'unread', repo, use: { for: 'app' } }, connect)).map((f) => f.step)).toEqual([start, { at: 'git', use: { for: 'app' } }])
})
