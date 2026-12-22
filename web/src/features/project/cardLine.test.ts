import { describe, expect, it } from 'vitest'
import type { CanvasService, Deployment } from '@/lib/types'
import { cardLine, firstSentence, liveLine, outcomeOf, reasonOf } from './cardLine'

const deployment = (o: Partial<Deployment> = {}) =>
  ({ id: 'old', status: 'active', statusDetail: '', createdAt: '2026-01-01T10:00:00Z', buildStartedAt: null, config: {}, ...o }) as Deployment

const service = (o: Partial<CanvasService> = {}) =>
  ({
    service: { id: 'a', name: 'api', kind: 'app' },
    config: {},
    deployment: deployment(),
    state: { is: 'online' },
    attention: [],
    domains: [],
    volumes: [],
    replicas: [],
    changes: 0,
    variablesChanged: false,
    settingsChanged: false,
    ...o,
  }) as unknown as CanvasService

const domains = [{ id: 'd', hostname: 'acme.dev', dns: { state: 'live' } }] as unknown as CanvasService['domains']
const attention = [{ kind: 'x', title: 'Listens on 127.0.0.1 only' }] as unknown as CanvasService['attention']

describe('the line of a card', () => {
  it('says nothing of a healthy service without an address, and the address of one that has it', () => {
    expect(cardLine(service())).toBeNull()
    expect(cardLine(service({ domains }))).toEqual({ text: 'acme.dev', tone: 'quiet' })
  })

  it('puts work before trouble, trouble before what a person should see to, and that before changes', () => {
    const all = { domains, attention, changes: 2, variablesChanged: true, failed: deployment({ id: 'new', statusDetail: 'Its image was not found.' }) }
    const next = deployment({ id: 'next', buildStartedAt: '2026-01-01T10:00:05Z' })
    expect(cardLine(service({ ...all, next, state: { is: 'online', doing: 'building', lastFailed: true } }))).toEqual({ text: 'Building', tone: 'work', since: '2026-01-01T10:00:05Z' })
    expect(cardLine(service({ ...all, state: { is: 'online', lastFailed: true } }))).toEqual({ text: 'Its image was not found', tone: 'danger' })
    expect(cardLine(service({ ...all, state: { is: 'online' } }))).toEqual({ text: 'Listens on 127.0.0.1 only', tone: 'warning' })
    expect(cardLine(service({ ...all, attention: [], state: { is: 'online' } }))).toEqual({ text: '2 changes', tone: 'change' })
  })

  it('times what is under way, not what waits', () => {
    const next = deployment({ id: 'next' })
    expect(cardLine(service({ next, state: { is: 'online', doing: 'deploying' } }))?.since).toBe('2026-01-01T10:00:00Z')
    expect(cardLine(service({ next, state: { is: 'online', doing: 'queued' } }))).toEqual({ text: 'Queued', tone: 'work', since: undefined })
    expect(cardLine(service({ next, state: { is: 'online', doing: 'waiting' } }))).toEqual({ text: 'Waiting for Checks', tone: 'work', since: undefined })
  })

  it('says why a service is down, and that it is when nobody knows why', () => {
    expect(cardLine(service({ state: { is: 'down' }, deployment: deployment({ status: 'crashed', statusDetail: 'port 3000 is not accepting connections. See its logs.' }) }))?.text).toBe('Port 3000 is not accepting connections')
    expect(cardLine(service({ state: { is: 'down' }, replicas: [{ oomKilled: true }] as unknown as CanvasService['replicas'] }))?.text).toBe('It ran out of memory')
    expect(cardLine(service({ state: { is: 'down' } }))?.text).toBe('Down')
  })

  it('names the state of one that does not serve or rests', () => {
    expect(cardLine(service({ domains, state: { is: 'stopped' } }))).toEqual({ text: 'Stopped', tone: 'quiet' })
    expect(cardLine(service({ domains, state: { is: 'asleep' } }))).toEqual({ text: 'Asleep', tone: 'quiet' })
    expect(cardLine(service({ state: { is: 'unknown' } }))).toEqual({ text: 'Cannot reach', tone: 'quiet' })
  })
})

describe('a reason', () => {
  it('ends at its first full stop, as on the server', () => {
    expect(firstSentence('')).toBe('')
    expect(firstSentence('The build failed. See its logs.')).toBe('The build failed')
    expect(firstSentence('exit code 1\nnpm ERR! missing script')).toBe('exit code 1')
    expect(firstSentence('node 22.4 is not available')).toBe('node 22.4 is not available')
    expect(firstSentence('  It did not listen on port 3000.  \n')).toBe('It did not listen on port 3000')
  })

  it('starts with what happened, not with how the server got to know', () => {
    expect(reasonOf({ statusDetail: 'deployment failed: container was killed: out of memory' })).toBe('It ran out of memory')
    expect(reasonOf({ statusDetail: 'deployment failed: container exited with code 1' })).toBe('Container exited with code 1')
    expect(reasonOf({ statusDetail: 'build failed: process "npm run build" did not complete' })).toBe('The build failed')
    expect(reasonOf(undefined)).toBe('')
  })
})

describe('what a deploy came to', () => {
  it('is live, failed, or neither', () => {
    expect(outcomeOf(service({ deployment: deployment({ id: 'new' }) }), 'new')).toBe('live')
    expect(outcomeOf(service({ deployment: deployment({ id: 'new', status: 'crashed' }) }), 'new')).toBe('failed')
    expect(outcomeOf(service({ failed: deployment({ id: 'new', status: 'failed' }) }), 'new')).toBe('failed')
    expect(outcomeOf(service(), 'new')).toBeNull()
    expect(outcomeOf(service({ deployment: deployment({ id: 'new', status: 'removed' }) }), 'new')).toBeNull()
  })

  it('says how long it took, from where the clock began', () => {
    expect(liveLine(deployment({ buildStartedAt: '2026-01-01T10:00:03Z', liveAt: '2026-01-01T10:01:15Z' })).text).toBe('Live · 1 min 12 s')
    expect(liveLine(deployment()).text).toBe('Live')
  })
})
