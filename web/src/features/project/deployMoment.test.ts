import { describe, expect, it } from 'vitest'
import type { CanvasService } from '@/lib/types'
import { nextMoment, type Moment } from './deployMoment'

const running = { id: 'old', status: 'active', statusDetail: '' }
const item = (o: object) => ({ config: {}, service: { kind: 'app' }, domains: [], deployment: running, settingsChanged: false, state: { is: 'online' }, ...o }) as unknown as CanvasService
const building = item({ next: { id: 'new', status: 'building' }, state: { is: 'online', doing: 'building' } })
const work: Moment = { deploymentId: 'new', phase: 'work' }

describe('a deploy on its card', () => {
  it('is at work until it ends, whatever it is doing', () => {
    expect(nextMoment(null, building, true)).toEqual(work)
    expect(nextMoment(work, item({ next: { id: 'new' }, state: { is: 'online', doing: 'deploying' } }), true)).toBe(work)
    expect(nextMoment({ deploymentId: 'new', phase: 'live' }, item({ next: { id: 'newer' }, state: { doing: 'queued' } }), true)).toEqual({ deploymentId: 'newer', phase: 'work' })
  })

  it('stands still while it waits for the checks', () => {
    expect(nextMoment(null, item({ next: { id: 'new' }, state: { is: 'online', doing: 'waiting' } }), true)).toBeNull()
  })

  it('ends live, failed, or without a word when it was cancelled', () => {
    expect(nextMoment(work, item({ deployment: { ...running, id: 'new' } }), true)?.phase).toBe('live')
    expect(nextMoment(work, item({ failed: { id: 'new', status: 'failed' }, state: { is: 'online', lastFailed: true } }), true)?.phase).toBe('failed')
    expect(nextMoment(work, item({}), true)?.phase).toBe('gone')
  })

  it('waits with its end until somebody looks', () => {
    const live = item({ deployment: { ...running, id: 'new' } })
    expect(nextMoment(work, live, false)).toBe(work)
    expect(nextMoment(work, live, true)?.phase).toBe('live')
  })

  it('stops saying live when it breaks at once', () => {
    const live: Moment = { deploymentId: 'new', phase: 'live' }
    expect(nextMoment(live, item({ deployment: { ...running, id: 'new' } }), true)).toBe(live)
    expect(nextMoment(live, item({ deployment: { ...running, id: 'new', status: 'crashed' }, state: { is: 'down' } }), true)?.phase).toBe('gone')
  })

  it('says nothing of a service that was well when the page opened', () => {
    expect(nextMoment(null, item({}), true)).toBeNull()
  })
})
