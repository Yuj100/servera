import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { answerOf, browserTrouble, creationOptions, forgetPasskey, isCancelled, passkeysWorkHere, requestOptions } from './passkeys'

const at = (origin: string) => vi.stubGlobal('window', { location: new URL(origin) })
beforeEach(() => {
  at('https://servera.example.com')
  vi.stubGlobal('PublicKeyCredential', class {})
  vi.stubGlobal('navigator', { credentials: {} })
})
afterEach(() => vi.unstubAllGlobals())

const list = (v: unknown) => [...new Uint8Array(v as ArrayBuffer)]

test('a passkey is asked for only at the address it belongs to, by a browser that knows them', () => {
  expect(passkeysWorkHere('https://servera.example.com')).toBe(true)
  expect(passkeysWorkHere('https://old.example.com')).toBe(false)
  expect(passkeysWorkHere('https://servera.example.com:8443')).toBe(false)
  // The server names none: a bare IP.
  expect(passkeysWorkHere(undefined)).toBe(false)
  // A page over plain HTTP has no such thing.
  vi.stubGlobal('navigator', {})
  expect(passkeysWorkHere('https://servera.example.com')).toBe(false)
  vi.stubGlobal('PublicKeyCredential', undefined)
  expect(passkeysWorkHere('https://servera.example.com')).toBe(false)
})

test('an older browser gets bytes where the server wrote text', () => {
  const made = creationOptions({ challenge: '-_8', rp: { id: 'x' }, user: { id: 'AQID', name: 'a', displayName: 'A' }, excludeCredentials: [{ type: 'public-key', id: 'BAU' }] })
  expect(list(made.challenge)).toEqual([251, 255])
  expect(list(made.user.id)).toEqual([1, 2, 3])
  expect(list(made.excludeCredentials![0].id)).toEqual([4, 5])
  expect(made.rp.id).toBe('x')
  const asked = requestOptions({ challenge: 'AQID', userVerification: 'required' })
  expect(list(asked.challenge)).toEqual([1, 2, 3])
  expect(asked.userVerification).toBe('required')
})

test('an answer that cannot write itself is written here', () => {
  const buffer = (...of: number[]) => new Uint8Array(of).buffer
  const answer = answerOf({
    id: '-_8',
    rawId: buffer(251, 255),
    type: 'public-key',
    toJSON: () => {
      throw new TypeError('Illegal invocation')
    },
    response: { clientDataJSON: buffer(1), authenticatorData: buffer(2), signature: buffer(3), userHandle: buffer(4) },
  } as unknown as PublicKeyCredential)
  expect(answer).toEqual({ id: '-_8', rawId: '-_8', type: 'public-key', clientExtensionResults: {}, response: { clientDataJSON: 'AQ', authenticatorData: 'Ag', signature: 'Aw', userHandle: 'BA' } })
})

test('what the person did is no trouble; what the browser could not do is', () => {
  expect(isCancelled(new DOMException('', 'NotAllowedError'))).toBe(true)
  expect(isCancelled(new DOMException('', 'AbortError'))).toBe(true)
  expect(isCancelled(new Error('no'))).toBe(false)
  expect(browserTrouble(new DOMException('', 'InvalidStateError'))).toContain('already has a passkey')
  expect(browserTrouble(new Error('from the server'))).toBeUndefined()
})

test('the browser is told of a removed passkey only at its own host', () => {
  const signalUnknownCredential = vi.fn(() => Promise.resolve())
  vi.stubGlobal('PublicKeyCredential', { signalUnknownCredential })
  forgetPasskey('old.example.com', 'a')
  expect(signalUnknownCredential).not.toHaveBeenCalled()
  forgetPasskey('servera.example.com', 'a')
  expect(signalUnknownCredential).toHaveBeenCalledWith({ rpId: 'servera.example.com', credentialId: 'a' })
  vi.stubGlobal('PublicKeyCredential', {})
  expect(() => forgetPasskey('servera.example.com', 'a')).not.toThrow()
})
