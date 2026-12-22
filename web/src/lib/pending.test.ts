import { describe, expect, it } from 'vitest'
import { pendingChanges, withStarted } from './pending'
import type { CanvasService, Deployment } from './types'

const deployment = (over: Partial<Deployment>) => ({ id: 'd', status: 'queued', trigger: 'manual', ...over }) as Deployment
const service = (over: Partial<CanvasService>) =>
  ({ service: { kind: 'service' }, state: { is: 'online' }, settingsChanged: true, variablesChanged: true, changes: 3, ...over }) as CanvasService

describe('a service whose deployment just started', () => {
  it('is at work, and nothing waits any more', () => {
    const live = deployment({ id: 'live', status: 'active' })
    const now = withStarted(service({ deployment: live }), deployment({ id: 'new' }))
    expect(now.state).toEqual({ is: 'online', doing: 'queued' })
    expect([now.deployment?.id, now.next?.id]).toEqual(['live', 'new'])
    expect(pendingChanges(now).any).toBe(false)
  })

  it('has the new one for its deployment when none runs', () => {
    expect(withStarted(service({ state: { is: 'none' } }), deployment({ id: 'new' }))).toMatchObject({ deployment: { id: 'new' }, state: { is: 'none', doing: 'queued' } })
    const stopped = withStarted(service({ state: { is: 'stopped' }, deployment: deployment({ id: 'old', status: 'removed' }) }), deployment({ id: 'new' }))
    expect([stopped.deployment?.id, stopped.next]).toEqual(['new', undefined])
  })

  it('keeps its changes when an older deployment runs again, which leaves some out', () => {
    const now = withStarted(service({ deployment: deployment({ id: 'live', status: 'active' }) }), deployment({ id: 'new', trigger: 'redeploy' }))
    expect(now.state.doing).toBe('queued')
    expect(pendingChanges(now).count).toBe(3)
  })

  it('has none when an older one is put back, which takes them away', () => {
    expect(pendingChanges(withStarted(service({ deployment: deployment({ id: 'live', status: 'active' }) }), deployment({ id: 'new', trigger: 'rollback' }))).any).toBe(false)
  })
})
