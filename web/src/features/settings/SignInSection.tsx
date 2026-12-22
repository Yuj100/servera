import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Pencil, Plus, ShieldCheck, Trash2, X } from 'lucide-react'
import { type FormEvent, type ReactNode, useState } from 'react'
import { toast } from 'sonner'
import { Dot, Section, listClass } from '@/components/OldPane'
import { GitHubMark } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { CheckboxMark } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { Field, Input, Select, Switch, Textarea } from '@/components/ui/Input'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Ext, Steps } from '@/components/ui/Steps'
import { api, errorMessage } from '@/lib/api'
import { githubQuery, keys } from '@/lib/queries'
import type { GroupMapping, SaveSignInProviderRequest, SignInProvider } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'

type Provider = SignInProvider

/**
 * Sign-in through identity providers (ADR 0065, ADR 0073): OpenID Connect, SAML and GitHub, what
 * the sign-in page offers, groups that give workspaces, SCIM provisioning, and whether passwords
 * stay for everyone or only the administrators.
 */
export function SignInSection() {
  const qc = useQueryClient()
  const settings = useQuery({ queryKey: keys.signInSettings, queryFn: api.signInSettings })
  const [editing, setEditing] = useState<Provider | 'new'>()
  const [removing, setRemoving] = useState<Provider>()
  const { workspaces } = useWorkspace()
  const refresh = () => Promise.all([qc.invalidateQueries({ queryKey: keys.signInSettings }), qc.invalidateQueries({ queryKey: keys.signInOptions })])
  const policy = useMutation({
    mutationFn: api.putSignInPolicy,
    onSuccess: (p) => {
      void refresh()
      toast.success(p.providersOnly ? 'Passwords are for administrators only' : 'Everyone can sign in with a password')
    },
  })
  const remove = useMutation({
    mutationFn: (p: Provider) => api.deleteSignInProvider(p.id),
    onSuccess: (_, p) => {
      setRemoving(undefined)
      void refresh()
      toast.success(`${p.name} removed`)
    },
  })
  const s = settings.data
  return (
    <div className="flex flex-col gap-10">
      <Section
        title="Identity providers"
        info="People sign in with an account they already have: Google, Microsoft, Okta, Keycloak, any OpenID Connect or SAML provider, or GitHub through this installation's GitHub App. A new person needs an invitation, unless a provider's e-mail domain or groups give them a workspace."
        action={
          <Button size="sm" onClick={() => setEditing('new')}>
            Add Provider
          </Button>
        }
      >
        {settings.isPending ? (
          <SkeletonRows rows={2} />
        ) : settings.isError ? (
          <ErrorState message={errorMessage(settings.error)} onRetry={() => void settings.refetch()} />
        ) : s!.providers.length === 0 ? (
          <p className="text-body text-fg-muted">None yet: everyone signs in with a password.</p>
        ) : (
          <ul className={listClass}>
            {s!.providers.map((p) => (
              <li key={p.id} className="flex items-center gap-3.5 px-3 py-3">
                {p.kind === 'github' ? (
                  <GitHubMark className="size-5 shrink-0 text-fg" />
                ) : p.kind === 'saml' ? (
                  <ShieldCheck className="size-5 shrink-0 text-fg-muted" aria-hidden />
                ) : (
                  <KeyRound className="size-5 shrink-0 text-fg-muted" aria-hidden />
                )}
                <div className="min-w-0 flex-1">
                  <p className="truncate text-body font-medium">{p.name}</p>
                  <p className="truncate text-caption text-fg-muted">
                    {p.kind === 'github' ? "GitHub, through the installation's app" : p.kind === 'saml' ? `SAML · ${hostOf(p.samlMetadataUrl) || 'metadata pasted'}` : hostOf(p.issuer)}
                    {p.allowedDomains.length > 0 && ` · ${p.allowedDomains.map((d) => '@' + d).join(', ')}`}
                    {p.joinWorkspaceId &&
                      ` · joins ${workspaces.find((w) => w.id === p.joinWorkspaceId)?.name ?? 'a workspace'} as ${p.joinRole}`}
                    {p.groupMappings.length > 0 && ` · ${p.groupMappings.length} ${p.groupMappings.length === 1 ? 'group' : 'groups'}`}
                    {p.scim && ' · SCIM'}
                  </p>
                </div>
                <IconButton size="sm" label={`Edit ${p.name}`} onClick={() => setEditing(p)}>
                  <Pencil className="size-3.5" />
                </IconButton>
                <IconButton size="sm" label={`Remove ${p.name}`} onClick={() => setRemoving(p)}>
                  <Trash2 className="size-3.5" />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        {s && (
          <Field label="Redirect URI" htmlFor="sso-redirect" hint="Give this to the provider when you register Servera there.">
            <CopyField id="sso-redirect" value={s.redirectUri} label="Copy the redirect URI" />
          </Field>
        )}
      </Section>

      {s && s.providers.length > 0 && (
        <Section title="Passwords">
          <div className="flex items-center gap-4">
            <div className="min-w-0 flex-1">
              <p className="flex items-center gap-2 text-body font-medium">
                <Dot tone={s.policy.providersOnly ? 'success' : 'neutral'} />
                Only through identity providers
              </p>
              <p className="mt-0.5 text-body text-fg-muted">The installation's administrators keep their password, in case a provider is down.</p>
            </div>
            <Switch
              label="Only through identity providers"
              checked={s.policy.providersOnly}
              disabled={policy.isPending}
              onChange={(on) => policy.mutate(on)}
            />
          </div>
        </Section>
      )}

      <DialogRoot open={editing !== undefined} onOpenChange={(o) => !o && setEditing(undefined)}>
        {editing !== undefined && (
          <DialogContent
            size="lg"
            title={editing === 'new' ? 'Add an identity provider' : `Edit ${editing.name}`}
          >
            <ProviderForm
              provider={editing === 'new' ? undefined : editing}
              redirectUri={s?.redirectUri ?? ''}
              samlEntityId={s?.samlEntityId ?? ''}
              samlAcsUrl={s?.samlAcsUrl ?? ''}
              onSCIMChanged={() => void refresh()}
              onCancel={() => setEditing(undefined)}
              onSaved={(p) => {
                setEditing(undefined)
                void refresh()
                toast.success(`${p.name} saved`)
              }}
            />
          </DialogContent>
        )}
      </DialogRoot>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(undefined)}
        title={`Remove ${removing?.name}?`}
        description="People who signed in with it sign in another way from now on. Their accounts stay."
        confirmLabel="Remove"
        loading={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing)}
      />
    </div>
  )
}

function hostOf(issuer?: string) {
  try {
    return issuer ? new URL(issuer).host : ''
  } catch {
    return issuer ?? ''
  }
}

/**
 * The providers the form knows by name: each fills the issuer from what that provider calls it (a
 * tenant, an Okta domain, a Keycloak realm) and says where Servera is registered there. Anything
 * else is a plain OpenID Connect issuer.
 */
type Preset = 'google' | 'microsoft' | 'okta' | 'keycloak' | 'oidc' | 'saml' | 'github'

const presetNames: Record<Preset, string> = {
  google: 'Google',
  microsoft: 'Microsoft',
  okta: 'Okta',
  keycloak: 'Keycloak',
  oidc: '',
  saml: '',
  github: 'GitHub',
}

const GUIDE = 'https://github.com/servera-build/servera/blob/main/docs/guides/sign-in.md'
const GOOGLE_ISSUER = 'https://accounts.google.com'
const MICROSOFT = /^https:\/\/login\.microsoftonline\.com\/([^/]+)\/v2\.0\/?$/
const KEYCLOAK = /^(https?:\/\/.+)\/realms\/([^/]+)\/?$/
const OKTA = /^https:\/\/([^/]+\.(?:okta|oktapreview|okta-emea)\.com)\/?$/

/** What a saved provider was made as, read back from its issuer. */
function presetOf(p?: Provider): { preset: Preset; tenant: string; oktaDomain: string; kcBase: string; realm: string } {
  const none = { tenant: '', oktaDomain: '', kcBase: '', realm: '' }
  if (!p) return { preset: 'google', ...none }
  if (p.kind === 'github') return { preset: 'github', ...none }
  if (p.kind === 'saml') return { preset: 'saml', ...none }
  const issuer = p.issuer ?? ''
  if (issuer.replace(/\/$/, '') === GOOGLE_ISSUER) return { preset: 'google', ...none }
  let m = MICROSOFT.exec(issuer)
  if (m) return { preset: 'microsoft', ...none, tenant: m[1] }
  m = OKTA.exec(issuer)
  if (m) return { preset: 'okta', ...none, oktaDomain: m[1] }
  m = KEYCLOAK.exec(issuer)
  if (m) return { preset: 'keycloak', ...none, kcBase: m[1], realm: m[2] }
  return { preset: 'oidc', ...none }
}

/** A host typed with or without its scheme and trailing slash. */
function bareHost(v: string) {
  return v.trim().replace(/^https?:\/\//, '').replace(/\/+$/, '')
}

function ProviderForm({
  provider,
  redirectUri,
  samlEntityId,
  samlAcsUrl,
  onSCIMChanged,
  onCancel,
  onSaved,
}: {
  provider?: Provider
  redirectUri: string
  samlEntityId: string
  samlAcsUrl: string
  onSCIMChanged: () => void
  onCancel: () => void
  onSaved: (p: Provider) => void
}) {
  const { workspaces } = useWorkspace()
  const initial = presetOf(provider)
  const [preset, setPreset] = useState<Preset>(initial.preset)
  const [name, setName] = useState(provider?.name ?? presetNames[initial.preset])
  const [issuer, setIssuer] = useState(provider?.issuer ?? '')
  const [tenant, setTenant] = useState(initial.tenant)
  const [oktaDomain, setOktaDomain] = useState(initial.oktaDomain)
  const [kcBase, setKcBase] = useState(initial.kcBase)
  const [realm, setRealm] = useState(initial.realm)
  const [clientId, setClientId] = useState(provider?.clientId ?? '')
  const [secret, setSecret] = useState('')
  const [domains, setDomains] = useState((provider?.allowedDomains ?? []).join(', '))
  const [trust, setTrust] = useState(provider?.trustEmail ?? false)
  const [join, setJoin] = useState(provider?.joinWorkspaceId ?? '')
  const [role, setRole] = useState<'viewer' | 'member' | 'admin'>(provider?.joinRole ?? 'member')
  const [metadataUrl, setMetadataUrl] = useState(provider?.samlMetadataUrl ?? '')
  const [metadataXml, setMetadataXml] = useState('')
  const [pasteXml, setPasteXml] = useState(!!provider?.hasSamlMetadata && !provider?.samlMetadataUrl)
  const [groupsClaim, setGroupsClaim] = useState(provider?.groupsClaim ?? '')
  const [mappings, setMappings] = useState<GroupMapping[]>(provider?.groupMappings ?? [])
  const [requireGroup, setRequireGroup] = useState(provider?.requireGroup ?? false)
  const [problem, setProblem] = useState('')
  const github = useQuery({ ...githubQuery, enabled: preset === 'github' && !provider })
  const kind = preset === 'github' ? 'github' : preset === 'saml' ? 'saml' : 'oidc'
  const save = useMutation({
    mutationFn: (iss: string) => {
      const input: SaveSignInProviderRequest = {
        kind,
        name: name.trim(),
        issuer: kind === 'oidc' ? iss : undefined,
        clientId: kind === 'oidc' ? clientId.trim() : undefined,
        clientSecret: kind === 'oidc' && secret ? secret : undefined,
        allowedDomains: domains
          .split(/[\s,]+/)
          .map((d) => d.trim())
          .filter(Boolean),
        // Entra never says an address was checked; a single tenant's addresses are the tenant's own.
        trustEmail: preset === 'microsoft' || (preset === 'oidc' && trust),
        joinWorkspaceId: join || undefined,
        joinRole: role,
        samlMetadataUrl: kind === 'saml' && !pasteXml ? metadataUrl.trim() || undefined : undefined,
        samlMetadata: kind === 'saml' && pasteXml ? metadataXml.trim() || undefined : undefined,
        groupsClaim: kind === 'github' ? undefined : groupsClaim.trim() || undefined,
        groupMappings: kind === 'github' ? [] : mappings.filter((m) => m.group.trim() && m.workspaceId),
        requireGroup: kind !== 'github' && requireGroup,
      }
      return provider ? api.updateSignInProvider(provider.id, input) : api.createSignInProvider(input)
    },
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onSaved,
  })
  const go = (e: FormEvent) => {
    e.preventDefault()
    setProblem('')
    let iss = issuer.trim()
    if (preset === 'google') iss = GOOGLE_ISSUER
    if (preset === 'microsoft') {
      const t = tenant.trim()
      if (['common', 'organizations', 'consumers'].includes(t.toLowerCase())) {
        setProblem('Use your own tenant: its Directory (tenant) ID or domain, not "' + t + '".')
        document.getElementById('sso-tenant')?.focus()
        return
      }
      iss = `https://login.microsoftonline.com/${t}/v2.0`
    }
    if (preset === 'okta') iss = `https://${bareHost(oktaDomain)}`
    if (preset === 'keycloak') {
      const base = kcBase.trim().replace(/\/+$/, '')
      iss = `${/^https?:\/\//.test(base) ? base : 'https://' + base}/realms/${realm.trim()}`
    }
    save.mutate(iss)
  }
  const pick = (p: Preset) => {
    // The name follows the provider until someone types their own.
    if (!name || name === presetNames[preset]) setName(presetNames[p])
    setPreset(p)
  }
  const redirect = <CopyField value={redirectUri} label="Copy the redirect URI" />
  const samlIds = (
    <div className="flex flex-col gap-2">
      <CopyField value={samlEntityId} label="Copy the entity ID" />
      <CopyField value={samlAcsUrl} label="Copy the ACS URL" />
    </div>
  )
  const app = github.data?.app
  return (
    <form onSubmit={go} className="flex flex-col gap-5">
      {!provider && (
        <>
          <Field label="Provider" htmlFor="sso-kind">
            <Select id="sso-kind" value={preset} onChange={(e) => pick(e.target.value as Preset)}>
              <option value="google">Google</option>
              <option value="microsoft">Microsoft Entra ID</option>
              <option value="okta">Okta</option>
              <option value="keycloak">Keycloak</option>
              <option value="oidc">Another OpenID Connect provider</option>
              <option value="saml">SAML 2.0 (ADFS, OneLogin, Shibboleth…)</option>
              <option value="github">GitHub</option>
            </Select>
          </Field>
          <SetupSteps preset={preset} redirect={redirect} samlIds={samlIds} appSettings={app?.permissionsUrl.replace(/\/permissions$/, '')} appPermissions={app?.permissionsUrl} />
        </>
      )}
      {preset === 'microsoft' && (
        <Field label="Directory (tenant) ID" htmlFor="sso-tenant" hint="On the app's Overview page, or your tenant's domain." error={problem}>
          <Input
            id="sso-tenant"
            required
            value={tenant}
            onChange={(e) => {
              setTenant(e.target.value)
              setProblem('')
            }} placeholder="00000000-0000-0000-0000-000000000000"
          />
        </Field>
      )}
      {preset === 'okta' && (
        <Field label="Okta domain" htmlFor="sso-okta">
          <Input id="sso-okta" required value={oktaDomain} onChange={(e) => setOktaDomain(e.target.value)} placeholder="example.okta.com" />
        </Field>
      )}
      {preset === 'keycloak' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Keycloak address" htmlFor="sso-kc">
            <Input id="sso-kc" required value={kcBase} onChange={(e) => setKcBase(e.target.value)} placeholder="https://auth.example.com" />
          </Field>
          <Field label="Realm" htmlFor="sso-realm">
            <Input id="sso-realm" required value={realm} onChange={(e) => setRealm(e.target.value)} placeholder="master" />
          </Field>
        </div>
      )}
      {preset === 'oidc' && (
        <Field label="Issuer" htmlFor="sso-issuer" hint="The provider's address: what comes before /.well-known/openid-configuration.">
          <Input id="sso-issuer" required value={issuer} onChange={(e) => setIssuer(e.target.value)} placeholder="https://auth.example.com" />
        </Field>
      )}
      {kind === 'saml' &&
        (pasteXml ? (
          <Field label="Identity provider metadata" htmlFor="sso-metadata-xml" hint={provider?.hasSamlMetadata ? 'Empty keeps the saved metadata.' : undefined}>
            <Textarea
              id="sso-metadata-xml"
              rows={5}
              required={!provider?.hasSamlMetadata}
              value={metadataXml}
              onChange={(e) => setMetadataXml(e.target.value)}
              placeholder="<EntityDescriptor …>"
              className="font-mono text-caption"
            />
          </Field>
        ) : (
          <Field label="Metadata URL" htmlFor="sso-metadata" hint="Fetched now; save again to fetch a renewed certificate.">
            <Input id="sso-metadata" type="url" required value={metadataUrl} onChange={(e) => setMetadataUrl(e.target.value)} placeholder="https://idp.example.com/metadata" />
          </Field>
        ))}
      {kind === 'saml' && (
        <button type="button" className="-mt-3 self-start text-caption font-medium text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg" onClick={() => setPasteXml((v) => !v)}>
          {pasteXml ? 'Use a metadata URL instead' : 'Paste the metadata XML instead'}
        </button>
      )}
      {kind === 'oidc' && (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Client ID" htmlFor="sso-client">
            <Input id="sso-client" required value={clientId} onChange={(e) => setClientId(e.target.value)} />
          </Field>
          <Field label="Client secret" htmlFor="sso-secret">
            <Input
              id="sso-secret"
              type="password"
              autoComplete="off"
              required={!provider}
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              placeholder={provider?.hasSecret ? 'Keep the saved secret' : ''}
            />
          </Field>
        </div>
      )}
      <Field label="Name on the button" htmlFor="sso-name" hint={`Continue with ${name || '…'}`}>
        <Input id="sso-name" required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} placeholder="Company account" />
      </Field>
      <Field label="E-mail domains" htmlFor="sso-domains" hint="Only these may sign in this way. Empty: any address with an account or invitation.">
        <Input id="sso-domains" value={domains} onChange={(e) => setDomains(e.target.value)} placeholder="example.com" />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Without an invitation, join" htmlFor="sso-join">
          <Select id="sso-join" value={join} onChange={(e) => setJoin(e.target.value)}>
            <option value="">No workspace: invitations only</option>
            {workspaces.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </Select>
        </Field>
        {join && (
          <Field label="As" htmlFor="sso-role">
            <Select id="sso-role" value={role} onChange={(e) => setRole(e.target.value === 'admin' ? 'admin' : e.target.value === 'viewer' ? 'viewer' : 'member')}>
              <option value="viewer">Viewer</option>
              <option value="member">Member</option>
              <option value="admin">Admin</option>
            </Select>
          </Field>
        )}
      </div>
      {preset === 'oidc' && (
        <button type="button" role="checkbox" aria-checked={trust} onClick={() => setTrust((v) => !v)} className="flex items-start gap-2.5 text-left">
          <span className="mt-0.5">
            <CheckboxMark checked={trust} />
          </span>
          <span>
            <span className="block text-body font-medium">Trust its e-mail addresses</span>
            <span className="block text-caption text-fg-muted">
              For a provider that does not say an address was checked. Only if you control who has an account there.
            </span>
          </span>
        </button>
      )}
      {kind !== 'github' && (
        <GroupMappings
          claim={groupsClaim}
          onClaim={setGroupsClaim}
          mappings={mappings}
          onMappings={setMappings}
          required={requireGroup}
          onRequired={setRequireGroup}
          saml={kind === 'saml'}
        />
      )}
      {provider && kind !== 'github' && <ScimRow provider={provider} onChanged={onSCIMChanged} />}
      {save.error && <ErrorState message={errorMessage(save.error)} />}
      <DialogFooter>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={save.isPending}>
          {provider ? 'Save' : 'Add Provider'}
        </Button>
      </DialogFooter>
    </form>
  )
}

/**
 * Groups that give workspaces (ADR 0073): each row names a group as the provider sends it, the
 * workspace it gives and the role. A membership made by hand is never changed by them.
 */
function GroupMappings({
  claim,
  onClaim,
  mappings,
  onMappings,
  required,
  onRequired,
  saml,
}: {
  claim: string
  onClaim: (v: string) => void
  mappings: GroupMapping[]
  onMappings: (m: GroupMapping[]) => void
  required: boolean
  onRequired: (v: boolean) => void
  saml: boolean
}) {
  const { workspaces } = useWorkspace()
  const set = (i: number, patch: Partial<GroupMapping>) => onMappings(mappings.map((m, j) => (j === i ? { ...m, ...patch } : m)))
  return (
    <div className="flex flex-col gap-3 border-t border-border pt-5">
      <div className="flex items-center justify-between gap-3">
        <p className="text-body font-medium">Groups</p>
        <Button
          size="sm"
          variant="ghost"
          icon={<Plus className="size-3.5" />}
          onClick={() => onMappings([...mappings, { group: '', workspaceId: workspaces[0]?.id ?? '', role: 'member' }])}
        >
          Add Group
        </Button>
      </div>
      {mappings.length === 0 ? (
        <p className="text-caption text-fg-muted">The provider's groups can give workspaces, and take them away when someone leaves a group.</p>
      ) : (
        <>
          <ul className="flex flex-col gap-2">
            {mappings.map((m, i) => (
              <li key={i} className="grid grid-cols-[1fr_1fr_7rem_auto] items-center gap-2">
                <Input aria-label="Group" value={m.group} onChange={(e) => set(i, { group: e.target.value })} placeholder="engineering" />
                <Select aria-label="Workspace" value={m.workspaceId} onChange={(e) => set(i, { workspaceId: e.target.value })}>
                  {workspaces.map((w) => (
                    <option key={w.id} value={w.id}>
                      {w.name}
                    </option>
                  ))}
                </Select>
                <Select
                  aria-label="Role"
                  value={m.role}
                  onChange={(e) => set(i, { role: e.target.value === 'admin' ? 'admin' : e.target.value === 'viewer' ? 'viewer' : 'member' })}
                >
                  <option value="viewer">Viewer</option>
                  <option value="member">Member</option>
                  <option value="admin">Admin</option>
                </Select>
                <IconButton size="sm" label="Remove this group" onClick={() => onMappings(mappings.filter((_, j) => j !== i))}>
                  <X className="size-3.5" />
                </IconButton>
              </li>
            ))}
          </ul>
          <Field
            label={saml ? 'Groups attribute' : 'Groups claim'}
            htmlFor="sso-groups-claim"
            hint={saml ? 'Empty: groups, or the usual group attributes of ADFS and Shibboleth.' : 'Empty: groups.'}
          >
            <Input id="sso-groups-claim" value={claim} onChange={(e) => onClaim(e.target.value)} placeholder="groups" />
          </Field>
          <button type="button" role="checkbox" aria-checked={required} onClick={() => onRequired(!required)} className="flex items-start gap-2.5 text-left">
            <span className="mt-0.5">
              <CheckboxMark checked={required} />
            </span>
            <span>
              <span className="block text-body font-medium">Only people in these groups</span>
              <span className="block text-caption text-fg-muted">Anyone else is turned away at sign-in.</span>
            </span>
          </button>
        </>
      )}
    </div>
  )
}

/** SCIM provisioning (ADR 0073): a token for the provider, shown once. */
function ScimRow({ provider, onChanged }: { provider: Provider; onChanged: () => void }) {
  const [shown, setShown] = useState<{ token: string; url: string }>()
  const [stopping, setStopping] = useState(false)
  // The dialog keeps the provider as it was opened: whether SCIM is on is followed here.
  const [on, setOn] = useState(provider.scim)
  const make = useMutation({
    mutationFn: () => api.createScimToken(provider.id),
    onSuccess: (t) => {
      setShown(t)
      setOn(true)
      onChanged()
    },
  })
  const stop = useMutation({
    mutationFn: () => api.deleteScimToken(provider.id),
    onSuccess: () => {
      setStopping(false)
      setOn(false)
      onChanged()
      toast.success('SCIM provisioning is off')
    },
  })
  return (
    <div className="flex items-center gap-3 border-t border-border pt-5">
      <div className="min-w-0 flex-1">
        <p className="flex items-center gap-2 text-body font-medium">
          <Dot tone={on ? 'success' : 'neutral'} />
          SCIM provisioning
        </p>
        <p className="mt-0.5 text-caption text-fg-muted">The provider adds people, deactivates them and keeps their groups.</p>
      </div>
      {on && (
        <Button size="sm" variant="ghost" onClick={() => setStopping(true)}>
          Turn Off
        </Button>
      )}
      <Button size="sm" loading={make.isPending} onClick={() => make.mutate()}>
        {on ? 'New Token' : 'Turn On'}
      </Button>
      <DialogRoot open={!!shown} onOpenChange={(o) => !o && setShown(undefined)}>
        {shown && (
          <DialogContent title="SCIM for this provider" description="Give both to the identity provider. The token is not shown again.">
            <div className="flex flex-col gap-4">
              <Field label="SCIM base URL" htmlFor="scim-url">
                <CopyField id="scim-url" value={shown.url} label="Copy the SCIM base URL" />
              </Field>
              <Field label="Token" htmlFor="scim-token">
                <CopyField id="scim-token" value={shown.token} label="Copy the token" />
              </Field>
            </div>
            <DialogFooter>
              <Button variant="primary" onClick={() => setShown(undefined)}>
                Done
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </DialogRoot>
      <ConfirmDialog
        open={stopping}
        onOpenChange={setStopping}
        title="Turn off SCIM provisioning?"
        description="The token stops working. Accounts and their workspaces stay as they are."
        confirmLabel="Turn Off"
        loading={stop.isPending}
        onConfirm={() => stop.mutate()}
      />
    </div>
  )
}

/** Where Servera is registered with each provider, and what to bring back from there. */
function SetupSteps({
  preset,
  redirect,
  samlIds,
  appSettings,
  appPermissions,
}: {
  preset: Preset
  redirect: ReactNode
  samlIds: ReactNode
  appSettings?: string
  appPermissions?: string
}) {
  const steps: Record<Preset, ReactNode[]> = {
    google: [
      <>
        In Google Cloud, open <Ext href="https://console.cloud.google.com/apis/credentials">Credentials</Ext> → Create credentials → OAuth client ID → Web
        application
      </>,
      <div className="flex flex-col gap-2">
        Add this under Authorized redirect URIs
        {redirect}
      </div>,
      <>Paste the client ID and secret Google shows below</>,
    ],
    microsoft: [
      <>
        In Microsoft Entra, open{' '}
        <Ext href="https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade">App registrations</Ext> → New registration
      </>,
      <div className="flex flex-col gap-2">
        Choose Web as the platform and add this redirect URI
        {redirect}
      </div>,
      <>Copy the tenant and client ID from its Overview, and make a client secret under Certificates &amp; secrets</>,
    ],
    okta: [
      <>In the Okta Admin Console: Applications → Create App Integration → OIDC, Web Application</>,
      <div className="flex flex-col gap-2">
        Add this as the Sign-in redirect URI
        {redirect}
      </div>,
      <>Assign the people who may sign in, then copy the client ID and secret</>,
    ],
    keycloak: [
      <>In your realm: Clients → Create client, with Client authentication on</>,
      <div className="flex flex-col gap-2">
        Add this under Valid redirect URIs
        {redirect}
      </div>,
      <>Copy the client secret from the Credentials tab</>,
    ],
    oidc: [
      <>Register Servera with the provider as a web application</>,
      <div className="flex flex-col gap-2">
        Give it this redirect URI
        {redirect}
      </div>,
      <>Paste its issuer, client ID and secret below</>,
    ],
    saml: [
      <>Add Servera to the identity provider as a SAML application (a relying party trust in ADFS)</>,
      <div className="flex flex-col gap-2">
        Give it this entity ID and assertion consumer (ACS) URL
        {samlIds}
      </div>,
      <>Send the e-mail address as the NameID or a mail attribute, sign the assertions, and send groups if you map them</>,
      <>Paste its metadata URL below</>,
    ],
    github: [
      <div className="flex flex-col gap-2">
        <span>
          In the {appSettings ? <Ext href={appSettings}>GitHub App's settings</Ext> : "GitHub App's settings"}, add this as a Callback URL
        </span>
        {redirect}
      </div>,
      <>
        Under {appPermissions ? <Ext href={appPermissions}>Permissions</Ext> : 'Permissions'}, set Account permissions → Email addresses to Read-only
      </>,
    ],
  }
  return (
    <div className="flex flex-col gap-2.5">
      <Steps>{steps[preset]}</Steps>
      <p className="pl-8 text-caption text-fg-muted">
        Stuck? The <Ext href={GUIDE}>sign-in guide</Ext> goes through it.
      </p>
    </div>
  )
}
