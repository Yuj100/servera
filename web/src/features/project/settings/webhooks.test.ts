import { describe, expect, it } from 'vitest'
import type { Environment, Webhook, WebhookEventInfo } from '@/lib/types'
import { eventLabel, gets, headersInput, receiverOf, titleOf, urlProblem, whichOf } from './webhooks'

const catalog = [
  { type: 'deployment.crashed', label: 'Crashed', severity: 'critical' },
  { type: 'deployment.failed', label: 'Failed', severity: 'warning' },
  { type: 'deployment.succeeded', label: 'Deployed', severity: 'info' },
  { type: 'monitor.resolved', label: 'Resolved', severity: 'info' },
].map((e): WebhookEventInfo => ({ ...e, group: '', description: '' }) as WebhookEventInfo)
const all = catalog.map((e) => e.type)
const environments = [
  { id: 'p', name: 'production' },
  { id: 's', name: 'staging' },
] as Environment[]
const hook = (o: Partial<Webhook>) => ({ name: '', url: 'https://ops.example.com/…', format: 'servera', events: all, environmentIds: [], ...o }) as Webhook

it('knows Slack and Discord by their address', () => {
  expect(receiverOf('https://hooks.slack.com/services/T0/B0/x')).toBe('slack')
  expect(receiverOf('https://discord.com/api/webhooks/1/x')).toBe('discord')
  expect(receiverOf('https://canary.discord.com/api/webhooks/1/x')).toBe('discord')
  expect(receiverOf('https://discord.com/channels/1')).toBe('servera')
  expect(receiverOf('https://hooks.slack.com.evil.example/x')).toBe('servera')
  expect(receiverOf('hooks.slack')).toBe('servera')
})

it('is called by its name, or by who receives it', () => {
  expect(titleOf(hook({ name: 'Ops' }))).toBe('Ops')
  expect(titleOf(hook({ format: 'slack' }))).toBe('Slack')
  expect(titleOf(hook({}))).toBe('ops.example.com')
})

it('says what is wrong with a URL as its field does', () => {
  expect(urlProblem('url must start with http:// or https://')).toBe('The URL must start with http:// or https://')
  expect(urlProblem('url destination is on a private or local network (10.0.0.5)')).toBe('The URL is on a private or local network (10.0.0.5)')
  expect(urlProblem('at most 20 custom headers')).toBeUndefined()
})

it('calls an event by its word', () => {
  expect(eventLabel('deployment.crashed', catalog)).toBe('Crashed')
  expect(eventLabel('test', catalog)).toBe('Test')
  expect(eventLabel('deployment.renamed', catalog)).toBe('deployment.renamed')
})

describe('which events', () => {
  it('knows the two sets whatever their order', () => {
    expect(whichOf([...all].reverse(), catalog)).toBe('all')
    expect(whichOf(['deployment.failed', 'deployment.crashed'], catalog)).toBe('problems')
    expect(whichOf(['deployment.crashed'], catalog)).toBe('some')
    expect(whichOf(['deployment.crashed', 'monitor.resolved'], catalog)).toBe('some')
  })
  it('says them where they are not the usual ones, by name when they are few', () => {
    expect(gets(hook({ events: ['deployment.failed', 'deployment.crashed'] }), catalog, environments)).toBe('')
    expect(gets(hook({}), catalog, environments)).toBe('Everything')
    expect(gets(hook({ events: ['monitor.resolved', 'deployment.crashed'], environmentIds: ['s'] }), catalog, environments)).toBe('Crashed, Resolved · staging')
    expect(gets(hook({ events: all.slice(1), environmentIds: ['s'] }), catalog, environments)).toBe('3 events · staging')
  })
})

it('changes only the headers that changed', () => {
  const row = (name: string, value: string, stored?: boolean) => ({ key: 0, name, value, stored })
  expect(headersInput([row('Authorization', '', true)], ['Authorization', 'X-Team'])).toEqual({ 'X-Team': null })
  expect(headersInput([row('Authorization', 'new', true), row(' X-New ', 'a'), row('', '')], ['Authorization'])).toEqual({ Authorization: 'new', 'X-New': 'a' })
  // One taken away and written again is not taken away: the server would do both, in any order.
  expect(headersInput([row('authorization', 'b')], ['Authorization'])).toEqual({ authorization: 'b' })
})
