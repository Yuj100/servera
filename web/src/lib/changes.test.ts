import { describe, expect, it } from 'vitest'
import { changeCount, settingLabel, settingValue, settingValues, unsetValue } from './changes'

describe('settings in words', () => {
  it('names a setting, and falls back to its path', () => {
    expect(settingLabel('deploy.replicas')).toBe('Replicas')
    expect(settingLabel('deploy.something.new')).toBe('deploy.something.new')
  })

  it('reads values', () => {
    expect(settingValue('deploy.replicas', 3)).toBe('3')
    expect(settingValue('deploy.drainSeconds', 30)).toBe('30 s')
    expect(settingValue('deploy.resources.memoryMB', 512)).toBe('512 MB')
    expect(settingValue('deploy.startCommand', null)).toBeNull()
    expect(settingValue('deploy.liveness', null)).toBe('off')
    expect(settingValue('deploy.liveness', true)).toBe('on')
    expect(settingValue('deploy.pageCheck', null)).toBe('on')
    expect(settingValue('deploy.pageCheck', false)).toBe('off')
    expect(settingValue('source.watchPaths', ['api/**', 'lib/**'])).toBe('api/**, lib/**')
    expect(settingValue('source.watchPaths', [])).toBeNull()
    expect(settingValue('deploy.startCommand', ['/app', 'two words'])).toBe("/app 'two words'")
  })

  it('says choices and sizes as the settings do', () => {
    expect(settingValue('build.builder', null)).toBe('Automatic')
    expect(settingValue('build.builder', 'static')).toBe('Static files')
    expect(settingValue('deploy.restartPolicy', 'on-failure')).toBe('On failure')
    expect(settingValue('deploy.restartPolicy', null)).toBeNull()
    expect(settingValue('deploy.resources.memoryMB', 1536)).toBe('1.5 GB')
    expect(settingValue('deploy.shmSizeMB', null)).toBeNull()
  })

  it('says scaling to zero as the switch it is', () => {
    expect(settingLabel('deploy.scale.minInstances')).toBe('Scale to zero')
    expect(settingValue('deploy.scale.minInstances', null)).toBe('off')
    expect(settingValue('deploy.scale.minInstances', 0)).toBe('on')
    expect(settingValue('deploy.scale.minInstances', 2)).toBe('2 always running')
  })

  it('shows how a long request begins, and every other setting whole', () => {
    const long = 'x'.repeat(5000)
    expect(settingValue('source.request.body', long)).toBe(`${'x'.repeat(300)}…`)
    expect(settingValue('source.request.headers', ['X-Key: 1', long])).toHaveLength(301)
    expect(settingValue('deploy.startCommand', long)).toBe(long)
    expect(settingValues('deploy.startCommand', long, `${long}y`)).toEqual([long, `${long}y`])
  })

  it('cuts two long values where they part', () => {
    const body = (n: number) => `${'x'.repeat(500)}${n}${'y'.repeat(500)}`
    const lead = `…${'x'.repeat(20)}`
    expect(settingValues('source.request.body', body(1), body(2))).toEqual([`${lead}1${'y'.repeat(279)}…`, `${lead}2${'y'.repeat(279)}…`])
    // One that only goes on where the other ends.
    expect(settingValues('source.request.body', 'x'.repeat(280), 'x'.repeat(400))).toEqual([lead, `…${'x'.repeat(140)}`])
    // They part early, or there is only one: from the beginning.
    expect(settingValues('source.request.body', `1${body(1)}`, `2${body(1)}`).map((v) => v?.slice(0, 2))).toEqual(['1x', '2x'])
    expect(settingValues('source.request.body', null, body(1))).toEqual([null, `${'x'.repeat(300)}…`])
    // An emoji is not cut in half.
    expect(settingValue('source.request.body', `${'x'.repeat(299)}😀${'x'.repeat(9)}`)).toBe(`${'x'.repeat(299)}…`)
  })

  it('counts each change once', () => {
    expect(changeCount({ fields: [1, 2], settings: ['deploy', 'database'], variables: [1], shared: [] })).toBe(4)
  })
})

it('says what a setting that is left alone comes to', () => {
  expect(['deploy.replicas', 'deploy.resources.memoryMB', 'networking.port', 'deploy.user', 'something.new'].map(unsetValue)).toEqual(['1', 'No limit', 'Automatic', 'Automatic', 'Not set'])
})
