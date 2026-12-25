// The browser's own passkeys (WebAuthn), without a library (ADR 0111). The server gives the options and
// checks the answer; what is here is the way between its JSON and the browser's bytes.

type Json = Record<string, unknown>
type Descriptor = { type: PublicKeyCredentialType; id: string; transports?: AuthenticatorTransport[] }

/**
 * Whether a passkey can be asked for on this page: the browser knows them, and this is the dashboard's
 * own address (`origin`, from the server), which they belong to.
 */
export function passkeysWorkHere(origin: string | undefined): boolean {
  return !!origin && origin === window.location.origin && typeof PublicKeyCredential !== 'undefined' && !!navigator.credentials
}

/** Whether the browser suggests passkeys in a field by itself. */
export async function suggestsPasskeys(): Promise<boolean> {
  try {
    return await PublicKeyCredential.isConditionalMediationAvailable()
  } catch {
    return false
  }
}

const bytes = (text: string) => Uint8Array.from(atob(text.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
const text = (of: ArrayBuffer) =>
  btoa(Array.from(new Uint8Array(of), (b) => String.fromCharCode(b)).join(''))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '')

const descriptors = (list: unknown) => (list as Descriptor[] | undefined)?.map((d) => ({ ...d, id: bytes(d.id) }))

/** The server's options for making one, as the browser takes them; its own way where it has one. */
export function creationOptions(json: Json): PublicKeyCredentialCreationOptions {
  if (typeof PublicKeyCredential.parseCreationOptionsFromJSON === 'function') return PublicKeyCredential.parseCreationOptionsFromJSON(json as unknown as PublicKeyCredentialCreationOptionsJSON)
  const user = json.user as { id: string; name: string; displayName: string }
  return {
    ...(json as unknown as PublicKeyCredentialCreationOptions),
    challenge: bytes(json.challenge as string),
    user: { ...user, id: bytes(user.id) },
    excludeCredentials: descriptors(json.excludeCredentials),
  }
}

/** The server's options for signing in, as the browser takes them. */
export function requestOptions(json: Json): PublicKeyCredentialRequestOptions {
  if (typeof PublicKeyCredential.parseRequestOptionsFromJSON === 'function') return PublicKeyCredential.parseRequestOptionsFromJSON(json as unknown as PublicKeyCredentialRequestOptionsJSON)
  return { ...(json as unknown as PublicKeyCredentialRequestOptions), challenge: bytes(json.challenge as string), allowCredentials: descriptors(json.allowCredentials) }
}

/** The browser's answer for the server. Some password managers put one in its place that cannot write itself. */
export function answerOf(credential: PublicKeyCredential): Json {
  try {
    return credential.toJSON() as unknown as Json
  } catch {
    const r = credential.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse
    return {
      id: credential.id,
      rawId: text(credential.rawId),
      type: credential.type,
      clientExtensionResults: {},
      response: r.attestationObject
        ? { clientDataJSON: text(r.clientDataJSON), attestationObject: text(r.attestationObject), transports: r.getTransports?.() ?? [] }
        : {
            clientDataJSON: text(r.clientDataJSON),
            authenticatorData: text(r.authenticatorData),
            signature: text(r.signature),
            userHandle: r.userHandle ? text(r.userHandle) : undefined,
          },
    }
  }
}

/** Tells the browser that a passkey is gone, so it is not suggested again. Not every browser listens. */
export function forgetPasskey(host: string, credentialId: string) {
  // A browser takes this only from the passkey's own host.
  if (host !== window.location.hostname) return
  const known = PublicKeyCredential as { signalUnknownCredential?: (gone: { rpId: string; credentialId: string }) => Promise<void> }
  void known.signalUnknownCredential?.({ rpId: host, credentialId })?.catch(() => {})
}

/** The person closed the browser's question, or the page took it back: nothing to say. */
export const isCancelled = (err: unknown) => err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError')

/**
 * The browser's question for a passkey; undefined when the person closed it, or the page took it back
 * (`signal`). What the browser could not do is thrown in words.
 */
export async function askPasskey(options: Json, signal?: AbortSignal): Promise<PublicKeyCredential | undefined> {
  if (signal?.aborted) return undefined
  try {
    const credential = (await navigator.credentials.get({ publicKey: requestOptions(options), signal })) as PublicKeyCredential | null
    return signal?.aborted ? undefined : (credential ?? undefined)
  } catch (err) {
    if (isCancelled(err)) return undefined
    throw new Error(browserTrouble(err) ?? 'The browser could not do this. Try again.', { cause: err })
  }
}

/** What the browser itself could not do, in words; undefined when it was not the browser. */
export function browserTrouble(err: unknown): string | undefined {
  if (!(err instanceof DOMException)) return undefined
  if (err.name === 'InvalidStateError') return 'This device already has a passkey for this account.'
  if (err.name === 'NotSupportedError' || err.name === 'ConstraintError') return 'This device cannot check that it is you. Use one with a fingerprint, a face or a PIN.'
  return 'The browser could not do this. Try again.'
}
