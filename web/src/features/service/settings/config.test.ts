import { describe, expect, it } from 'vitest'
import type { CanvasService, ServiceConfig } from '@/lib/types'
import { anyWaiting, deployedConfig, disconnected, fromRepo, isOn, isSet, isWaiting, onlySends, putBack, valueAt, withValue } from './config'

const config = (over: Partial<ServiceConfig> = {}): ServiceConfig => ({
  source: { type: 'repo', repo: 'acme/api', autoDeploy: true },
  build: {},
  deploy: { resources: {} },
  networking: {},
  backup: {},
  ...over,
})

describe('another source', () => {
  const image = config({ source: { type: 'image', image: 'nginx:1', autoDeploy: false, autoUpdate: { startHour: 2, endHour: 5 } } })
  it('leaves nothing behind that was set for the image', () => {
    expect(disconnected(image).source).toMatchObject({ type: '', image: '', autoUpdate: undefined })
    expect(fromRepo(image, 'acme/api', 'main').source).toMatchObject({ type: 'repo', repo: 'acme/api', branch: 'main', image: '', autoUpdate: undefined })
  })
})

describe('a setting by its path', () => {
  it('is read and changed without touching the rest', () => {
    const before = config()
    const after = withValue(before, 'deploy.resources.memoryMB', 512)
    expect(valueAt(after, 'deploy.resources.memoryMB')).toBe(512)
    expect(valueAt(before, 'deploy.resources.memoryMB')).toBeUndefined()
    expect(after.source).toBe(before.source)
  })

  it('has a value of its own only when it says something else than the default', () => {
    expect(isSet(config(), 'deploy.replicas')).toBe(false)
    expect(isSet(withValue(config(), 'deploy.replicas', 1), 'deploy.replicas')).toBe(false)
    expect(isSet(withValue(config(), 'deploy.replicas', 3), 'deploy.replicas')).toBe(true)
    expect(isSet(withValue(config(), 'deploy.restartPolicy', 'on-failure'), 'deploy.restartPolicy')).toBe(false)
    expect(isSet(withValue(config(), 'source.watchPaths', []), 'source.watchPaths')).toBe(false)
    // Stopping the old version at once is a choice, not an empty field.
    expect(isSet(withValue(config(), 'deploy.overlapSeconds', 0), 'deploy.overlapSeconds')).toBe(true)
    // So is a function that may stop: its scale is there, with nothing in it.
    expect(isSet(withValue(config(), 'deploy.scale', { minInstances: 0 }), 'deploy.scale')).toBe(true)
  })
})

describe('a switch that is on by itself', () => {
  const on = withValue(config(), 'deploy.pageCheck', true)
  const off = withValue(config(), 'deploy.pageCheck', false)

  it('is on until somebody turns it off, and only off is a value of its own', () => {
    expect([config(), on, off].map((c) => isOn(c, 'deploy.pageCheck'))).toEqual([true, true, false])
    expect([config(), on, off].map((c) => isSet(c, 'deploy.pageCheck'))).toEqual([false, false, true])
    expect(isOn(config(), 'deploy.liveness')).toBe(false)
  })

  it('waits for a deploy when it was turned off, not when it is said to be on', () => {
    expect(isWaiting(off, config(), 'deploy.pageCheck')).toBe(true)
    expect(anyWaiting(off, config())).toBe(true)
    expect(isWaiting(on, config(), 'deploy.pageCheck')).toBe(false)
    expect(anyWaiting(on, config())).toBe(false)
  })

  it('is turned on in so many words: the server keeps what it is not told', () => {
    expect(valueAt(putBack(on, config()), 'deploy.pageCheck')).toBe(true)
    expect(valueAt(putBack(off, config()), 'deploy.pageCheck')).toBe(false)
  })
})

describe('what waits for a deploy', () => {
  it('is measured against the deployment on its way, else the running one', () => {
    const node = (d?: object, next?: object) => ({ deployment: d, next }) as unknown as CanvasService
    const running = { status: 'active', config: config() }
    const coming = { status: 'building', config: withValue(config(), 'deploy.replicas', 2) }
    expect(deployedConfig(node())).toBeUndefined()
    expect(deployedConfig(node(running))).toBe(running.config)
    expect(deployedConfig(node(running, coming))).toBe(coming.config)
    expect(deployedConfig(node({ ...running, status: 'removed' }))).toBeUndefined()
  })

  it('is what differs, and nothing before the first deployment', () => {
    const changed = withValue(config(), 'deploy.startCommand', 'node server.js')
    expect(isWaiting(changed, config(), 'deploy.startCommand')).toBe(true)
    expect(isWaiting(changed, config(), 'deploy.replicas')).toBe(false)
    expect(isWaiting(changed, undefined, 'deploy.startCommand')).toBe(false)
  })

  it('is not a default that was edited and put back, however the deployment wrote it', () => {
    const written = withValue(config(), 'deploy.maxRestarts', 10)
    expect(isWaiting(config(), written, 'deploy.maxRestarts')).toBe(false)
    expect(valueAt(putBack(config(), written), 'deploy.maxRestarts')).toBe(10)
    expect(valueAt(putBack(written, config()), 'deploy.maxRestarts')).toBeUndefined()
    expect(valueAt(putBack(withValue(config(), 'deploy.maxRestarts', 3), written), 'deploy.maxRestarts')).toBe(3)
  })

  it('is no request where there was none, and none that goes back to GET', () => {
    expect(putBack(config(), config()).source).toEqual(config().source)
    const request = (method?: 'GET' | 'POST') => config({ source: { type: 'http', autoDeploy: false, request: { url: 'https://a.dev', method } } })
    expect(anyWaiting(putBack(request('GET'), request()), request())).toBe(false)
    expect(isWaiting(request('GET'), request(), 'source.request.method')).toBe(false)
    expect(isWaiting(request('POST'), request(), 'source.request.method')).toBe(true)
  })

  it('leaves out the update window, which applies when it is saved', () => {
    const window = withValue(config(), 'source.autoUpdate', { startHour: 2, endHour: 5 })
    expect(anyWaiting(window, config())).toBe(false)
    expect(anyWaiting(withValue(window, 'networking.port', 3000), config())).toBe(true)
  })
})

it('only sends a request until a directory is deployed over it', () => {
  const upload = (upload?: string) => ({ deployment: { source: { upload } } }) as Pick<CanvasService, 'deployment'>
  const request = config({ source: { type: 'http', autoDeploy: false } })
  expect(onlySends(request, { deployment: null })).toBe(true)
  expect(onlySends(request, upload())).toBe(true)
  expect(onlySends(request, upload('u1'))).toBe(false)
  expect(onlySends(config({ source: { type: 'image', autoDeploy: false } }), upload())).toBe(false)
})
