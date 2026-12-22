import { afterEach, describe, expect, it, vi } from 'vitest'
import { endLine, execURL, fromBase64, toBase64, whyRefused } from './terminalProtocol'

describe('terminal protocol', () => {
  it('round-trips UTF-8 input through base64', () => {
    const text = 'ls -la ~/çğü ✓\r'
    expect(new TextDecoder().decode(fromBase64(toBase64(text)))).toBe(text)
  })

  it('decodes raw bytes, including ones that are not valid UTF-8 alone', () => {
    expect(Array.from(fromBase64(btoa(String.fromCharCode(0x1b, 0x5b, 0xe2, 0x9c))))).toEqual([0x1b, 0x5b, 0xe2, 0x9c])
  })

  it('builds the exec URL with a TTY, the replica and the size', () => {
    const u = new URL(execURL('svc', 'env', 'db', 1, 120, 40, { protocol: 'https:', host: 'servera.example.com' }))
    expect(u.protocol).toBe('wss:')
    expect(u.host).toBe('servera.example.com')
    expect(u.pathname).toBe('/api/v1/services/svc/exec')
    expect(Object.fromEntries(u.searchParams)).toEqual({ environment: 'env', mode: 'db', tty: '1', replica: '1', cols: '120', rows: '40' })
  })

  it('uses ws on a plain HTTP installation', () => {
    expect(execURL('svc', 'env', 'shell', 0, 80, 24, { protocol: 'http:', host: 'servera.localhost' })).toMatch(/^ws:\/\/servera\.localhost\//)
  })
})

describe('the end of a session', () => {
  const on = { running: true, replaced: false }

  it('says why, and a code only when it is not the usual one', () => {
    expect(endLine({ by: 'exit', code: 0 }, 'api', on)).toBe('The session ended')
    expect(endLine({ by: 'exit', code: 130 }, 'api', on)).toBe('The session ended with exit code 130')
    expect(endLine({ by: 'loss' }, 'api', on)).toBe('The connection was lost')
    expect(endLine({ by: 'error', message: 'the container is paused' }, 'api', on)).toBe('The container is paused')
    expect(endLine({ by: 'no shell' }, 'api', on)).toBe('This image has no shell')
  })

  it('puts what happened to the service first', () => {
    expect(endLine({ by: 'exit', code: 137 }, 'api', { running: true, replaced: true })).toBe('A newer deployment took its place')
    expect(endLine({ by: 'loss' }, 'api', { running: false, replaced: false })).toBe('api is not running any more')
  })
})

describe('a refused session', () => {
  afterEach(() => vi.unstubAllGlobals())
  const answer = (r: () => Promise<Response>) => vi.stubGlobal('fetch', vi.fn(r))
  const url = 'wss://servera.example.com/api/v1/services/svc/exec?mode=shell'

  it('asks again without the upgrade for the reason', async () => {
    answer(async () => Response.json({ error: 'you do not have permission for this action' }, { status: 403 }))
    expect(await whyRefused(url)).toEqual({ by: 'refused', message: 'you do not have permission for this action' })
    expect(fetch).toHaveBeenCalledWith('https://servera.example.com/api/v1/services/svc/exec?mode=shell')
  })

  it('knows a proxy without WebSockets from a server that is gone', async () => {
    answer(async () => new Response('WebSocket protocol violation', { status: 426 }))
    expect(await whyRefused(url)).toMatchObject({ by: 'error', message: expect.stringMatching(/proxy/) })
    answer(async () => new Response('<h1>Bad Gateway</h1>', { status: 502 }))
    expect(await whyRefused(url)).toEqual({ by: 'error', message: 'Servera did not answer' })
    answer(async () => Promise.reject(new TypeError('Failed to fetch')))
    expect(await whyRefused(url)).toEqual({ by: 'error', message: 'Servera did not answer' })
  })
})
