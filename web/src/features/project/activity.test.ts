import { describe, expect, it } from 'vitest'
import type { ActivityEntry, ChangeSet, DeploymentStatus } from '@/lib/types'
import { happening } from './activity'

const at = '2026-12-22T10:00:00Z'
const names = new Map([
  ['a', 'api'],
  ['w', 'worker'],
])

type Plain = NonNullable<ActivityEntry['deployment']>
const plain = (more: Partial<Plain>) => happening({ at, deployment: { id: 'd', serviceId: 'a', service: 'api', status: 'active', trigger: 'push', source: {}, ...more } }, names)!

type Touched = Partial<ChangeSet['summary'][number]>
const set = (summary: Touched[], more: Partial<ChangeSet> = {}) =>
  happening(
    {
      at,
      changeSet: {
        id: 's',
        createdAt: at,
        message: '',
        author: 'Ada Lovelace',
        summary: summary.map((s, i) => ({ serviceId: 'aw'[i], name: ['api', 'worker'][i], settings: [], variables: [], shared: [], ...s })),
        deployments: summary.map((_, i) => ({ id: `d${i}`, serviceId: 'aw'[i], status: 'active' as DeploymentStatus })),
        ...more,
      },
    },
    names,
  )!

describe('a deployment on its own', () => {
  it('is called by the commit it brought, or the image', () => {
    expect(plain({ source: { commit: 'a1b2c3d4e5', message: 'Fix the totals\n\nThey were off by one.' } }).title).toBe('Fix the totals')
    expect(plain({ source: { commit: 'a1b2c3d4e5' } }).title).toBe('Commit a1b2c3d')
    expect(plain({ trigger: 'manual', image: 'docker.io/library/redis:8@sha256:00' }).title).toBe('Deployed redis:8')
    expect(plain({ trigger: 'manual', image: 'ghcr.io/acme/api:2.14' }).title).toBe('Deployed acme/api:2.14')
    expect(plain({ trigger: 'cli' }).title).toBe('Deployed')
  })
  it('is called by what it was for otherwise', () => {
    expect(plain({ trigger: 'rollback', source: { commit: 'a1b2c3d4e5', message: 'Fix the totals' } }).title).toBe('Put back “Fix the totals”')
    expect(plain({ trigger: 'rollback', image: 'redis:8' }).title).toBe('Put back redis:8')
    expect(plain({ trigger: 'image-auto-update', image: 'postgres:18.2' }).title).toBe('Updated to postgres:18.2')
    expect(plain({ trigger: 'move' }).title).toBe('Moved to another server')
    expect(plain({ trigger: 'something-new' }).title).toBe('Something-new')
  })
  it('says how it went only when that is not what was wanted', () => {
    expect(plain({})).toMatchObject({ services: ['api'], deployment: { id: 'd', serviceId: 'a' } })
    expect(plain({}).problem ?? plain({}).doing ?? plain({}).dropped).toBeUndefined()
    expect(plain({ status: 'removed' }).dropped).toBeUndefined()
    expect(plain({ status: 'building' }).doing).toBe('Building')
    expect(plain({ status: 'skipped' }).dropped).toBe('Skipped')
    expect(plain({ status: 'failed', statusDetail: 'deployment failed: container exited with code 1\nmore' }).problem).toBe('It stopped while starting')
    expect(plain({ status: 'failed', statusDetail: 'deployment failed: container exited with code 1; it last printed: Error: MAIL_FROM is not set' }).problem).toBe('Error: MAIL_FROM is not set')
    expect(plain({ status: 'crashed' }).problem).toBe('Crashed')
    expect(plain({ status: 'crashed' }).held).toBeUndefined()
  })
})

describe('changes deployed together', () => {
  it('are called by their note', () => {
    expect(set([{}], { message: 'Raise the limits ' })).toMatchObject({ title: 'Raise the limits', services: ['api'], who: 'Ada Lovelace' })
  })
  it('are called by what changed when there is none', () => {
    const one = (path: string, to: unknown) => set([{ settings: [{ path, from: null, to }] }]).title
    expect(one('deploy.replicas', 3)).toBe('Set replicas to 3')
    expect(one('deploy.resources.memoryMB', 512)).toBe('Set memory limit to 512 MB')
    expect(one('deploy.resources.cpus', 2)).toBe('Set CPU limit to 2 vCPU')
    expect(one('deploy.startCommand', null)).toBe('Removed the start command')
    expect(one('deploy.startCommand', 'node --max-old-space-size=2048 dist/server.js')).toBe('Changed the start command')
    expect(one('source.waitForCI', true)).toBe('Turned wait for checks on')
    expect(one('deploy.scale.minInstances', 0)).toBe('Turned scale to zero on')
    const v = (key: string, change: 'added' | 'edited' | 'removed') => ({ key, change })
    expect(set([{ variables: [v('PORT', 'added')] }]).title).toBe('Added PORT')
    expect(set([{ variables: [v('PORT', 'removed'), v('HOST', 'removed')] }]).title).toBe('Deleted PORT and HOST')
    expect(set([{ variables: [v('PORT', 'added'), v('HOST', 'edited'), v('KEY', 'edited')] }]).title).toBe('Changed PORT, HOST and KEY')
    expect(set([{ settings: [{ path: 'deploy.replicas', from: 1, to: 2 }], variables: [v('A', 'added'), v('B', 'added')] }, { shared: [v('A', 'added'), v('C', 'added')] }]).title).toBe(
      'Changed replicas, A and 2 more',
    )
    expect(set([{}]).title).toBe('Deployed')
  })
  it('open only when there is more to say than their title does', () => {
    const v = (key: string, change: 'added' | 'edited' | 'removed') => ({ key, change })
    const replicas = { path: 'deploy.replicas', from: 1, to: 3 }
    expect(set([{ settings: [replicas] }])).toMatchObject({ title: 'Set replicas from 1 to 3', whole: true })
    expect(set([{ variables: [v('PORT', 'added'), v('HOST', 'added')] }])).toMatchObject({ title: 'Added PORT and HOST', whole: true })
    expect(set([{}])).toMatchObject({ title: 'Deployed', whole: true })
    // Another service, a note, a value too long to say, a shared variable, or names left out.
    expect(set([{ settings: [replicas] }, {}]).whole).toBeFalsy()
    expect(set([{ settings: [replicas] }], { message: 'For the sale' }).whole).toBeFalsy()
    expect(set([{ settings: [{ path: 'deploy.startCommand', from: 'node --max-old-space-size=2048 dist/server.js', to: 'npm start' }] }])).toMatchObject({ title: 'Set start command to npm start' })
    expect(set([{ settings: [{ path: 'deploy.startCommand', from: 'npm start', to: null }] }]).whole).toBeFalsy()
    expect(set([{ shared: [v('PORT', 'added')] }]).whole).toBeFalsy()
    expect(set([{ variables: ['A', 'B', 'C', 'D'].map((k) => v(k, 'added')) }]).whole).toBeFalsy()
    expect(set([{ variables: [v('PORT', 'added'), v('HOST', 'edited')] }]).whole).toBeFalsy()
  })
  it('name the service that failed, and keep each one’s deployment', () => {
    const s = set([{}, {}], {
      deployments: [
        { id: 'd0', serviceId: 'a', status: 'building' },
        { id: 'd1', serviceId: 'w', status: 'failed', statusDetail: 'pre-deploy command exited with code 2' },
      ],
    })
    expect(s.problem).toBe('worker: The pre-deploy command failed')
    expect(s.changes?.map((c) => [c.name, c.deployment])).toEqual([
      ['api', 'd0'],
      ['worker', 'd1'],
    ])
  })
  it('say what was held back, after what failed', () => {
    const held = { status: 'failed' as DeploymentStatus, statusDetail: 'Not switched: / answers 500 on the new version. Visitors still have the version before.' }
    expect(plain(held)).toMatchObject({ problem: 'Held back: / answers 500 on the new version', held: true })
    const two = (worker: string) =>
      set([{}, {}], { deployments: [{ id: 'd0', serviceId: 'a', ...held }, { id: 'd1', serviceId: 'w', status: worker as DeploymentStatus, statusDetail: 'out of memory' }] })
    expect(two('active')).toMatchObject({ problem: 'api was held back: / answers 500 on the new version', held: true })
    expect(two('failed')).toMatchObject({ problem: 'worker: It ran out of memory' })
    expect(two('failed').held).toBeUndefined()
  })
  it('know the services of a set that lists none', () => {
    const s = set([], {
      deployments: [
        { id: 'd0', serviceId: 'w', status: 'active' },
        { id: 'd1', serviceId: 'gone', status: 'active' },
      ],
    })
    expect(s.services).toEqual(['worker', 'A deleted service'])
  })
})
