import type { SaveSignInProviderRequest, SignInProvider } from '@/lib/types'

/**
 * The providers the dialog knows by name: each asks for what that provider calls it (a tenant, an
 * Okta domain, a Keycloak realm) and makes the issuer from it. Any other is a plain OpenID Connect
 * issuer, or SAML metadata.
 */
export type Preset = 'google' | 'microsoft' | 'okta' | 'keycloak' | 'github' | 'oidc' | 'saml'

export const PRESETS: Array<{ id: Preset; label: string }> = [
  { id: 'google', label: 'Google' },
  { id: 'microsoft', label: 'Microsoft Entra ID' },
  { id: 'okta', label: 'Okta' },
  { id: 'keycloak', label: 'Keycloak' },
  { id: 'github', label: 'GitHub' },
  { id: 'oidc', label: 'OpenID Connect' },
  { id: 'saml', label: 'SAML' },
]

/** What the sign-in page calls it unless someone names it; the last two have no name of their own. */
const NAMES: Record<Preset, string> = { google: 'Google', microsoft: 'Microsoft', okta: 'Okta', keycloak: 'Keycloak', github: 'GitHub', oidc: '', saml: '' }

export type JoinRole = SignInProvider['joinRole']

export interface ProviderFields {
  name: string
  tenant: string
  okta: string
  keycloak: string
  realm: string
  issuer: string
  clientId: string
  secret: string
  metadataUrl: string
  metadata: string
  /** The metadata is pasted, not fetched from its URL. */
  pasted: boolean
  domains: string
  trust: boolean
  /** The workspace that people of the domains join by themselves; empty: only with an invitation. */
  join: string
  role: JoinRole
}

const GOOGLE = 'https://accounts.google.com'
const MICROSOFT = /^https:\/\/login\.microsoftonline\.com\/([^/]+)\/v2\.0\/?$/
const KEYCLOAK = /^(https?:\/\/.+)\/realms\/([^/]+)\/?$/
const OKTA = /^https:\/\/([^/]+\.(?:okta|oktapreview|okta-emea)\.com)\/?$/

/** What a saved provider was made as, read back from its issuer. */
export function presetOf(p: SignInProvider): Preset {
  if (p.kind !== 'oidc') return p.kind
  const issuer = p.issuer ?? ''
  if (issuer.replace(/\/$/, '') === GOOGLE) return 'google'
  if (MICROSOFT.test(issuer)) return 'microsoft'
  if (OKTA.test(issuer)) return 'okta'
  if (KEYCLOAK.test(issuer)) return 'keycloak'
  return 'oidc'
}

/** The form as it opens: a provider as it is saved, without its secret, or a new one. */
export function fieldsOf(preset: Preset, p?: SignInProvider): ProviderFields {
  const issuer = p?.issuer ?? ''
  const realm = KEYCLOAK.exec(issuer)
  return {
    name: p?.name ?? NAMES[preset],
    tenant: MICROSOFT.exec(issuer)?.[1] ?? '',
    okta: OKTA.exec(issuer)?.[1] ?? '',
    keycloak: realm?.[1] ?? '',
    realm: realm?.[2] ?? '',
    issuer,
    clientId: p?.clientId ?? '',
    secret: '',
    metadataUrl: p?.samlMetadataUrl ?? '',
    metadata: '',
    pasted: !!p?.hasSamlMetadata && !p.samlMetadataUrl,
    domains: (p?.allowedDomains ?? []).join(', '),
    trust: p?.trustEmail ?? false,
    join: p?.joinWorkspaceId ?? '',
    role: p?.joinRole ?? 'member',
  }
}

/** A tenant that anyone with a Microsoft account is in would let everyone in. */
export const sharedTenant = (tenant: string) => ['common', 'organizations', 'consumers'].includes(tenant.trim().toLowerCase())

/** A host typed with or without its scheme and trailing slash. */
const bareHost = (v: string) => v.trim().replace(/^https?:\/\//, '').replace(/\/+$/, '')

/** The address the provider answers OpenID Connect on. */
export function issuerOf(preset: Preset, f: ProviderFields): string {
  if (preset === 'google') return GOOGLE
  if (preset === 'microsoft') return `https://login.microsoftonline.com/${f.tenant.trim()}/v2.0`
  if (preset === 'okta') return `https://${bareHost(f.okta)}`
  if (preset === 'keycloak') {
    const base = f.keycloak.trim().replace(/\/+$/, '')
    return `${/^https?:\/\//.test(base) ? base : `https://${base}`}/realms/${f.realm.trim()}`
  }
  return f.issuer.trim()
}

export const domainsOf = (text: string) => [...new Set(text.split(/[\s,;]+/).map((d) => d.replace(/^@/, '').toLowerCase()))].filter(Boolean)

/**
 * What is saved, as a request that changes nothing but what `change` says: saving replaces a whole
 * provider, except the secret and the metadata, which stay when they are left out.
 */
export function savedAs(p: SignInProvider, change: Partial<SaveSignInProviderRequest> = {}): SaveSignInProviderRequest {
  const { kind, name, issuer, clientId, allowedDomains, trustEmail, joinWorkspaceId, joinRole, groupsClaim, groupMappings, requireGroup } = p
  return { kind, name, issuer, clientId, allowedDomains, trustEmail, joinWorkspaceId, joinRole, groupsClaim, groupMappings, requireGroup, ...change }
}

/** The form as a request; a provider that exists keeps its groups, which have a dialog of their own. */
export function requestOf(preset: Preset, f: ProviderFields, p?: SignInProvider): SaveSignInProviderRequest {
  const kind = preset === 'github' || preset === 'saml' ? preset : 'oidc'
  const allowedDomains = domainsOf(f.domains)
  return {
    kind,
    name: f.name.trim(),
    ...(kind === 'oidc' && { issuer: issuerOf(preset, f), clientId: f.clientId.trim(), clientSecret: f.secret.trim() || undefined }),
    ...(kind === 'saml' && (f.pasted ? { samlMetadata: f.metadata.trim() || undefined } : { samlMetadataUrl: f.metadataUrl.trim() || undefined })),
    allowedDomains,
    // Entra never says that an address was checked; the addresses of one tenant are the tenant's own.
    trustEmail: preset === 'microsoft' || (preset === 'oidc' && f.trust),
    // Only people of a domain can come without an invitation.
    joinWorkspaceId: (allowedDomains.length > 0 && f.join) || undefined,
    joinRole: f.role,
    groupsClaim: p?.groupsClaim,
    groupMappings: p?.groupMappings ?? [],
    requireGroup: p?.requireGroup ?? false,
  }
}

/** Whether everything it asks for is there; a provider that exists keeps a secret and metadata that are left empty. */
export function complete(preset: Preset, f: ProviderFields, p?: SignInProvider): boolean {
  const client = [f.clientId, f.secret || (p?.hasSecret && 'kept')]
  const asked: Record<Preset, Array<string | false | undefined>> = {
    google: client,
    microsoft: [f.tenant, ...client],
    okta: [f.okta, ...client],
    keycloak: [f.keycloak, f.realm, ...client],
    github: [],
    oidc: [f.issuer, ...client],
    saml: [f.pasted ? f.metadata || (p?.hasSamlMetadata && 'kept') : f.metadataUrl],
  }
  return [f.name, ...asked[preset]].every((v) => v && v.trim())
}

/** Where a provider is, for telling two of a kind apart: "acme.okta.com". */
export function whereOf(p: SignInProvider): string {
  if (p.kind === 'github') return 'This Servera’s GitHub App'
  const at = p.kind === 'saml' ? p.samlMetadataUrl : p.issuer
  if (!at) return 'SAML, from pasted metadata'
  return URL.canParse(at) ? new URL(at).host : at
}
