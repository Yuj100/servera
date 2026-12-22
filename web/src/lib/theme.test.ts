import { afterEach, expect, test, vi } from 'vitest'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.resetModules()
})

/** A window on a light device, with what was chosen in it before. */
async function open(chosen?: string) {
  let light = true
  const on: Record<string, (e?: unknown) => void> = {}
  const root = { dataset: {} as { theme?: string } }
  const kept = new Map(chosen ? [['servera.theme', chosen]] : [])
  vi.stubGlobal('window', { addEventListener: (type: string, l: () => void) => (on[type] = l) })
  vi.stubGlobal('document', { documentElement: root })
  vi.stubGlobal('localStorage', { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => kept.set(k, v) })
  vi.stubGlobal('matchMedia', () => ({
    get matches() {
      return light
    },
    addEventListener: (_: string, l: () => void) => (on.device = l),
  }))
  const { setTheme } = await import('./theme')
  return {
    setTheme,
    kept: () => kept.get('servera.theme'),
    look: () => root.dataset.theme,
    deviceTurns: (to: 'light' | 'dark') => {
      light = to === 'light'
      on.device()
    },
    chosenElsewhere: (theme: string) => {
      kept.set('servera.theme', theme)
      on.storage({ key: 'servera.theme' })
    },
  }
}

test('the device is followed while nothing in the window shows the choice', async () => {
  const w = await open()
  w.deviceTurns('dark')
  expect(w.look()).toBe('dark')
  w.deviceTurns('light')
  expect(w.look()).toBe('light')
})

test('a choice stays whatever the device does, until it is automatic again', async () => {
  const w = await open('light')
  w.setTheme('dark')
  w.deviceTurns('light')
  expect([w.look(), w.kept()]).toEqual(['dark', 'dark'])
  w.setTheme('system')
  expect(w.look()).toBe('light')
})

test('what another tab chooses is taken over', async () => {
  const w = await open('light')
  w.chosenElsewhere('dark')
  expect(w.look()).toBe('dark')
})
