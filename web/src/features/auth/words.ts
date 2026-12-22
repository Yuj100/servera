import { AWAY, errorMessage, isApiError } from '@/lib/api'
import { isAway, isOffline } from '@/lib/away'
import { browserTrouble } from '@/lib/passkeys'

export const MIN_PASSWORD = 12

/** What went wrong, and the field it stands under; without one it stands under the form. */
export interface Trouble {
  field?: 'token' | 'name' | 'email' | 'password' | 'code'
  text: string
  /** Where it goes on from here, as a link after the words. */
  way?: { label: string; go: () => void }
}

/** "too many attempts" as a sentence: "Too many attempts." */
export function fullSentence(text: string) {
  const t = text.trim()
  if (!t) return 'Servera could not do this.'
  return t[0].toUpperCase() + t.slice(1) + (/[.!?…]$/.test(t) ? '' : '.')
}

export const OFFLINE = 'This device is offline.'
const patience = (message: string) => (message.includes('15 minutes') ? 'Too many tries for this account. Try again in 15 minutes.' : 'Too many tries. Try again in a minute.')

/** The server's answer to a form of the entrance, in words, at the field it is about. */
export function troubleOf(err: unknown): Trouble {
  if (isAway(err)) return { text: isOffline() ? OFFLINE : AWAY }
  const text = errorMessage(err)
  if (!isApiError(err)) return { text: fullSentence(text) }
  const says = (part: string) => text.toLowerCase().includes(part)
  if (err.status === 429) return { text: patience(text) }
  if (says('email or password')) return { field: 'password', text: 'The email or the password is not right.' }
  if (says('disabled')) return { field: 'email', text: 'This account is disabled. Ask your administrator.' }
  if (says('identity provider')) return { text: 'Only administrators sign in with a password here.' }
  if (says('setup token')) return { field: 'token', text: 'This is not the token the installer printed.' }
  if (says('the code is not right')) return { field: 'code', text: 'This code is not right.' }
  if (says('unknown')) return { field: 'code', text: 'This code is not right, or it has expired.' }
  if (says('enter your name')) return { field: 'name', text: 'Enter your name.' }
  if (says('password')) return { field: 'password', text: `Use at least ${MIN_PASSWORD} characters.` }
  return { text: fullSentence(text) }
}

/** Why a passkey did not sign them in: in the server's words, or the browser's. */
export function passkeyTrouble(err: unknown): string {
  if (isAway(err)) return isOffline() ? OFFLINE : AWAY
  if (!isApiError(err)) return browserTrouble(err) ?? fullSentence(errorMessage(err))
  if (err.status === 429) return patience(err.message)
  if (err.message.includes('disabled')) return 'This account is disabled. Ask your administrator.'
  if (err.message.includes('identity provider')) return 'Only administrators sign in with a passkey here.'
  return fullSentence(err.message)
}

const address = (pattern: RegExp) => (v: string) => (pattern.test(v.trim()) ? undefined : v.trim() ? 'This is not an email address.' : 'Enter your email.')
/** An account that an identity provider made may have an address without a dot. */
export const checkEmail = address(/^[^@\s]+@[^@\s]+$/)
/** What the server asks of a new account (`emailRe`). */
export const checkNewEmail = address(/^[^@\s]+@[^@\s]+\.[^@\s]+$/)
export const checkPassword = (v: string) => (v ? undefined : 'Enter your password.')
export const checkNewPassword = (v: string) => (v.length >= MIN_PASSWORD ? undefined : `Use at least ${MIN_PASSWORD} characters.`)
export const checkName = (v: string) => (v.trim() ? undefined : 'Enter your name.')

/**
 * The way back in for whoever lost a password or their codes: a command on the server, because an
 * installation has no mail server it can count on (docs/guides/account-security.md). Only an address that
 * a shell takes as one word goes into it.
 */
export function resetCommand(lost: 'password' | 'codes', email: string) {
  const who = /^[\w.+-]+@[\w.-]+$/.test(email) ? email : 'you@example.com'
  return `docker exec servera-server servera-server account ${lost === 'password' ? 'reset-password' : 'reset-two-step'} ${who}`
}

/** Which terminal asks: the agent in it, when it says so, and its computer. */
export const whoAsks = ({ agent, client }: { agent?: string; client: string }) => (agent ? [agent, client].filter(Boolean).join(' on ') : client || 'The Servera CLI')

/** A code of the command line as the server keeps it: ABCD-EFGH, however it was typed. */
export function terminalCode(typed: string) {
  const bare = typed.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 8)
  return bare.length > 4 ? `${bare.slice(0, 4)}-${bare.slice(4)}` : bare
}
