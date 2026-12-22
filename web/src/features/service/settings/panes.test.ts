import { describe, expect, it } from 'vitest'
import { settingPanes, settingPlace } from './panes'

const ids = (kind: string) => settingPanes(kind).map((p) => p.id)

describe('the parts of a service’s settings', () => {
  it('are an app’s: a database has a page of its own', () => {
    expect(ids('app')).toEqual(['source', 'networking', 'deploy', 'scale', 'alerts'])
    expect(ids('database')).toEqual([])
  })
})

describe('an address', () => {
  it('leads to its part, and names the row to light', () => {
    expect(settingPlace('app')).toEqual({ pane: 'top' })
    expect(settingPlace('app', 'general', 'icon')).toEqual({ pane: 'top', row: 'icon' })
    expect(settingPlace('app', 'networking')).toEqual({ pane: 'networking', row: undefined })
    expect(settingPlace('app', 'networking', 'api.example.com')).toEqual({ pane: 'networking', row: 'api.example.com' })
  })

  it('still finds what the parts were called before', () => {
    expect(settingPlace('app', 'build')).toEqual({ pane: 'source', row: 'build.builder' })
    expect(settingPlace('app', 'storage')).toEqual({ pane: 'scale', row: 'volume' })
    expect(settingPlace('app', 'danger')).toEqual({ pane: 'top', row: 'delete' })
  })

  it('finds the row in a database’s one page', () => {
    expect(settingPlace('database')).toEqual({ pane: 'top', row: undefined })
    expect(settingPlace('database', 'deploy', 'deploy.restartPolicy')).toEqual({ pane: 'top', row: 'deploy.restartPolicy' })
    expect(settingPlace('database', 'database', 'standby')).toEqual({ pane: 'top', row: 'standby' })
    expect(settingPlace('database', 'storage')).toEqual({ pane: 'top', row: 'volume' })
    expect(settingPlace('database', 'danger')).toEqual({ pane: 'top', row: 'delete' })
  })

  it('leads to the row whose dialog holds the setting', () => {
    expect(settingPlace('app', 'deploy', 'deploy.liveness')).toEqual({ pane: 'deploy', row: 'deploy.healthcheckPath' })
    expect(settingPlace('app', 'scale', 'deploy.scale.concurrency')).toEqual({ pane: 'scale', row: 'deploy.scale.maxInstances' })
  })

  it('opens the page when this service has no such one', () => {
    expect(settingPlace('app', 'database')).toEqual({ pane: 'top' })
    expect(settingPlace('app', 'backups')).toEqual({ pane: 'top' })
    expect(settingPlace('app', 'nonsense', 'x')).toEqual({ pane: 'top' })
  })
})
