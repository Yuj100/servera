import type { ComposeVariable } from '@/lib/types'

/** Words of a name whose secret is handed out by somebody else: a random one would not open anything. */
const GIVEN = new Set(
  ('API ACCESS CLIENT PUBLIC PRIVATE LICENSE LICENCE SSH DEPLOY SITE SMTP MAIL EMAIL IMAP LDAP AWS S3 GCP AZURE GOOGLE GITHUB GITLAB GH OPENAI ' +
    'ANTHROPIC HF NPM STRIPE PAYPAL TWILIO SENDGRID MAILGUN RESEND POSTMARK SLACK DISCORD TELEGRAM BOT CLOUDFLARE CF TUNNEL OAUTH OAUTH2 OIDC SAML SSO ' +
    'WEBHOOK SENTRY CAPTCHA RECAPTCHA HCAPTCHA TURNSTILE').split(' '),
)
/** A token is somebody else's too, unless its name says it guards this very app. */
const OWN_TOKEN = /(^|_)(ADMIN|INTERNAL|SESSION|JWT|ROOT|RPC|METRICS|SETUP|CSRF|AUTH)(_|$)/

/**
 * A secret only the file's own services have to agree on, such as a new database's password: any
 * random value will do, so Servera makes one instead of asking.
 */
export function madeHere(v: ComposeVariable): boolean {
  if (!v.secret || !v.required) return false
  const name = v.name.toUpperCase()
  if (name.split(/[^A-Z0-9]+/).some((w) => GIVEN.has(w))) return false
  return !/TOKEN/.test(name) || OWN_TOKEN.test(name)
}

export function randomSecret(): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
  const bytes = crypto.getRandomValues(new Uint8Array(32))
  return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('')
}

/** The variables that have to be filled in before the file can be imported. */
export function unanswered(variables: ComposeVariable[], typed: Record<string, string>): ComposeVariable[] {
  return variables.filter((v) => v.required && !typed[v.name]?.trim() && !madeHere(v))
}

/** What the import is given: what was typed, and a secret for each one that is made here. */
export function answers(variables: ComposeVariable[], typed: Record<string, string>): Record<string, string> {
  const out = typedOnly(typed)
  for (const v of variables) if (!out[v.name] && madeHere(v)) out[v.name] = randomSecret()
  return out
}

/** A field left empty is no answer: the file's own default stands. */
export function typedOnly(typed: Record<string, string>): Record<string, string> {
  return Object.fromEntries(Object.entries(typed).filter(([, v]) => v.trim() !== ''))
}

/** Whether the text is an address and nothing else: the file is then fetched from it. */
export function linkIn(text: string): string | undefined {
  return /^\s*(https?:\/\/[^\s"'<>]+)\s*$/i.exec(text)?.[1]
}
