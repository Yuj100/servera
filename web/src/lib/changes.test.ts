import { describe, expect, it } from 'vitest'
import { changeCount, settingLabel, settingValue } from './changes'

describe('settings in words', () => {
  it('names a setting, and falls back to its path', () => {
    expect(settingLabel('deploy.replicas')).toBe('Replicas')
    expect(settingLabel('deploy.something.new')).toBe('deploy.something.new')
  })

  it('reads values', () => {
    expect(settingValue('deploy.replicas', 3)).toBe('3')
    expect(settingValue('deploy.drainSeconds', 30)).toBe('30s')
    expect(settingValue('deploy.resources.memoryMB', 512)).toBe('512 MB')
    expect(settingValue('deploy.startCommand', null)).toBeNull()
    expect(settingValue('deploy.liveness', null)).toBe('off')
    expect(settingValue('deploy.liveness', true)).toBe('on')
    expect(settingValue('deploy.pageCheck', null)).toBe('on')
    expect(settingValue('deploy.pageCheck', false)).toBe('off')
    expect(settingValue('source.watchPaths', ['api/**', 'lib/**'])).toBe('api/**, lib/**')
  })

  it('counts each change once', () => {
    expect(changeCount({ fields: [1, 2], settings: ['deploy', 'database'], variables: [1], shared: [] })).toBe(4)
  })
})
