import { describe, expect, it } from 'vitest'
import { defaultName, eventsOf, nameAfter, scopeOf } from './kinds'

const d = {
  events: ['node.offline', 'node.online', 'deployment.failed', 'deployment.recovered', 'deployment.succeeded'],
  problemEvents: ['node.offline', 'node.online', 'deployment.failed', 'deployment.recovered'],
  platformEvents: ['node.offline', 'node.online'],
}

describe('scopeOf', () => {
  it('knows the three choices, in whatever order the events are kept', () => {
    expect(scopeOf([...d.events].reverse(), d)).toBe('all')
    expect(scopeOf([...d.problemEvents].reverse(), d)).toBe('problems')
    expect(scopeOf(d.platformEvents, d)).toBe('servers')
  })
  it('does not take a list made through the API for one of them', () => {
    expect(scopeOf(['deployment.failed'], d)).toBe('some')
    expect(scopeOf(['deployment.failed', 'deployment.succeeded'], d)).toBe('some')
  })
  it('reads back what it sends', () => {
    expect(eventsOf('all', d)).toEqual(['*'])
    for (const scope of ['problems', 'servers'] as const) expect(scopeOf(eventsOf(scope, d), d)).toBe(scope)
  })
})

describe('defaultName', () => {
  it('is where the channel goes, when that says something', () => {
    expect(defaultName('email', { email: ' ops@example.com ' }, [])).toBe('ops@example.com')
    expect(defaultName('telegram', { chatId: '-100', chatName: 'Ops' }, [])).toBe('Ops')
    expect(defaultName('webhook', { url: 'https://hooks.example.com:8443/servera?key=1' }, [])).toBe('hooks.example.com:8443')
  })
  it('is the kind when it does not', () => {
    expect(defaultName('slack', { url: 'https://hooks.slack.com/services/T/B/x' }, [])).toBe('Slack')
    expect(defaultName('telegram', { chatId: '-100', chatName: '' }, [])).toBe('Telegram')
    expect(defaultName('webhook', { url: 'not yet' }, [])).toBe('Webhook')
  })
  it('counts on when it is taken', () => {
    expect(defaultName('slack', {}, ['Slack'])).toBe('Slack 2')
    expect(defaultName('slack', {}, ['Slack', 'Slack 2', 'Discord'])).toBe('Slack 3')
  })
})

describe('nameAfter', () => {
  const ops = { kind: 'telegram' as const, name: 'Ops', target: 'Ops', chatName: 'Ops' }
  const mail = { kind: 'email' as const, name: 'a@example.com', target: 'a@example.com' }
  it('follows a channel that is called after where it goes', () => {
    expect(nameAfter(ops, { chatId: '-1', chatName: 'Status' }, [])).toBe('Status')
    expect(nameAfter(mail, { email: 'b@example.com' }, ['b@example.com'])).toBe('b@example.com 2')
    expect(nameAfter({ kind: 'webhook', name: 'a.example.com', target: 'https://a.example.com/…' }, { url: 'https://b.example.com/x' }, [])).toBe('b.example.com')
  })
  it('leaves a name that was given to it, and one that stays where it is', () => {
    expect(nameAfter({ ...ops, name: 'On call' }, { chatId: '-1', chatName: 'Status' }, [])).toBe('On call')
    expect(nameAfter(ops, {}, [])).toBe('Ops')
    expect(nameAfter(ops, { botToken: '1:a' }, [])).toBe('Ops')
  })
})
