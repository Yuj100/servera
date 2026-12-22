import { afterEach, expect, test, vi } from 'vitest'
import { ApiError } from '@/lib/api'
import { checkEmail, checkNewEmail, checkNewPassword, fullSentence, passkeyTrouble, resetCommand, terminalCode, troubleOf, whoAsks } from './words'

afterEach(() => vi.unstubAllGlobals())

test("the server's refusals stand at the field they are about", () => {
  const at = (status: number, message: string) => troubleOf(new ApiError(status, message))
  // Word for word as internal/server says them.
  expect(at(401, 'email or password is incorrect')).toEqual({ field: 'password', text: 'The email or the password is not right.' })
  expect(at(403, "this account is disabled; ask the installation's administrator").field).toBe('email')
  expect(at(403, 'a valid setup token is required: the installer prints it, and it is SERVERA_SETUP_TOKEN in /opt/servera/.env').field).toBe('token')
  expect(at(401, 'the code is not right: use the current code from your authenticator app, or a recovery code').field).toBe('code')
  expect(at(404, 'this login code is unknown or expired').field).toBe('code')
  expect(at(404, 'this login code is unknown, expired or already used').field).toBe('code')
  expect(at(422, 'enter your name').field).toBe('name')
  expect(at(422, 'a password of at least 12 characters is required').field).toBe('password')
})

test('what no field is about stands under the form', () => {
  const at = (status: number, message: string) => troubleOf(new ApiError(status, message))
  expect(at(403, 'this installation signs in through its identity provider: use the button above').field).toBeUndefined()
  expect(at(429, 'too many failed sign-ins for this account; try again in 15 minutes').text).toContain('15 minutes')
  expect(at(429, 'too many attempts, try again in a minute').text).toContain('a minute')
  expect(at(500, 'the database did not answer in time')).toEqual({ text: 'The database did not answer in time.' })
  expect(at(502, 'Request failed (502)').text).toBe('Cannot reach Servera. Try again in a moment.')
  expect(troubleOf(new Error('allow cookies'))).toEqual({ text: 'Allow cookies.' })
})

test('a passkey that does not sign in says why, and never asks for a longer password', () => {
  const at = (status: number, message: string) => passkeyTrouble(new ApiError(status, message))
  expect(at(401, 'the passkey was not accepted: sign in with your password')).toBe('The passkey was not accepted: sign in with your password.')
  expect(at(401, 'this device did not check that it is you: use one with a PIN, a fingerprint or a face')).toContain('did not check that it is you')
  expect(at(403, "this account is disabled; ask the installation's administrator")).toBe('This account is disabled. Ask your administrator.')
  expect(at(403, 'this installation signs in through its identity provider: use the button above')).toBe('Only administrators sign in with a passkey here.')
  expect(at(429, 'too many attempts, try again in a minute')).toBe('Too many tries. Try again in a minute.')
  expect(passkeyTrouble(new DOMException('raw words', 'SecurityError'))).toBe('The browser could not do this. Try again.')
})

test('without a network it is the device that is named, except where Servera runs on it', () => {
  const at = (hostname: string, onLine: boolean) => {
    vi.stubGlobal('navigator', { onLine })
    vi.stubGlobal('location', { hostname })
    return troubleOf(new ApiError(0, '')).text
  }
  expect(at('servera.example.com', false)).toBe('This device is offline.')
  expect(at('servera.example.com', true)).toBe('Cannot reach Servera. Try again in a moment.')
  for (const here of ['localhost', 'servera.localhost', '127.0.0.1', '[::1]']) expect(at(here, false)).toBe('Cannot reach Servera. Try again in a moment.')
  expect(at('notlocalhost', false)).toBe('This device is offline.')
})

test('messages become sentences', () => {
  expect(fullSentence('too many attempts')).toBe('Too many attempts.')
  expect(fullSentence('Try again?')).toBe('Try again?')
  expect(fullSentence(' ')).toBe('Servera could not do this.')
})

test('a new account needs what the server asks for, signing in only an address', () => {
  expect(checkNewEmail('alex@acme.example')).toBeUndefined()
  expect(checkNewEmail('alex@acme')).toBe('This is not an email address.')
  expect(checkEmail('alex@acme')).toBeUndefined()
  expect(checkEmail('alex')).toBe('This is not an email address.')
  expect(checkEmail(' ')).toBe('Enter your email.')
  expect(checkNewPassword('elevenchars')).toBeDefined()
  expect(checkNewPassword('twelve chars')).toBeUndefined()
})

test('a terminal code is one, however it was typed', () => {
  expect(terminalCode('bcdfghjk')).toBe('BCDF-GHJK')
  expect(terminalCode(' BCDF - ghjk ')).toBe('BCDF-GHJK')
  expect(terminalCode('bcdf')).toBe('BCDF')
})

test('the command that opens an account again names it, and never carries more than an address', () => {
  expect(resetCommand('password', 'alex+x@acme.example')).toBe('docker exec servera-server servera-server account reset-password alex+x@acme.example')
  expect(resetCommand('codes', 'alex@acme.example')).toBe('docker exec servera-server servera-server account reset-two-step alex@acme.example')
  for (const odd of ['', 'alex', 'a;reboot@acme.example', '$(id)@acme.example', '-x@acme.example --all']) {
    expect(resetCommand('password', odd)).toMatch(/ you@example\.com$/)
  }
})

test('a terminal is named after its agent and its computer', () => {
  expect(whoAsks({ agent: 'Claude Code', client: 'laptop' })).toBe('Claude Code on laptop')
  expect(whoAsks({ client: 'laptop' })).toBe('laptop')
  expect(whoAsks({ agent: 'Codex', client: '' })).toBe('Codex')
  expect(whoAsks({ client: '' })).toBe('The Servera CLI')
})
