import { describe, expect, it } from 'vitest'
import { settingPanes, settingPlace } from './panes'

const ids = (kind: string) => settingPanes(kind).map((p) => p.id)

describe('the panes of a service', () => {
  it('are one page for a database', () => {
    expect(ids('app')).toEqual(['general', 'source', 'networking', 'deploy', 'scale', 'alerts'])
    expect(ids('database')).toEqual(['general'])
  })
})

describe('an address', () => {
  it('opens its pane, and names the row to light', () => {
    expect(settingPlace('app')).toEqual({ pane: 'general' })
    expect(settingPlace('app', 'networking')).toEqual({ pane: 'networking', row: undefined })
    expect(settingPlace('app', 'networking', 'api.example.com')).toEqual({ pane: 'networking', row: 'api.example.com' })
  })

  it('still finds what the sections of the one long page were called', () => {
    expect(settingPlace('app', 'build')).toEqual({ pane: 'source', row: 'build.builder' })
    expect(settingPlace('app', 'storage')).toEqual({ pane: 'scale', row: 'volume' })
    expect(settingPlace('app', 'danger')).toEqual({ pane: 'general', row: 'delete' })
  })

  it('finds the row in a database’s one page', () => {
    expect(settingPlace('database')).toEqual({ pane: 'general', row: undefined })
    expect(settingPlace('database', 'deploy', 'deploy.restartPolicy')).toEqual({ pane: 'general', row: 'deploy.restartPolicy' })
    expect(settingPlace('database', 'database', 'standby')).toEqual({ pane: 'general', row: 'standby' })
    expect(settingPlace('database', 'storage')).toEqual({ pane: 'general', row: 'volume' })
    expect(settingPlace('database', 'danger')).toEqual({ pane: 'general', row: 'delete' })
  })

  it('leads to the row whose dialog holds the setting', () => {
    expect(settingPlace('app', 'deploy', 'deploy.liveness')).toEqual({ pane: 'deploy', row: 'deploy.healthcheckPath' })
    expect(settingPlace('app', 'scale', 'deploy.scale.concurrency')).toEqual({ pane: 'scale', row: 'deploy.scale.maxInstances' })
  })

  it('opens the first pane when this service has no such one', () => {
    expect(settingPlace('app', 'database')).toEqual({ pane: 'general' })
    expect(settingPlace('app', 'backups')).toEqual({ pane: 'general' })
    expect(settingPlace('app', 'nonsense', 'x')).toEqual({ pane: 'general' })
  })
})
