import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { CodeField } from '@/components/code/CodeField'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { Pick, PickList, Tick } from '@/components/ui/PickList'
import { Ext, Steps } from '@/components/ui/Steps'
import { api } from '@/lib/api'
import { githubQuery } from '@/lib/queries'
import type { SignInProvider } from '@/lib/types'
import { useWorkspace } from '@/lib/workspace'
import { ProviderMark } from './ProviderMark'
import { fieldsOf, PRESETS, presetOf, requestOf, sharedTenant, type JoinRole, type Preset, type ProviderFields } from './providers'

const GUIDE = 'https://github.com/servera-build/servera/blob/main/docs/guides/sign-in.md'

/** What a provider asks for when Servera is registered with it. */
export interface Addresses {
  redirectUri: string
  samlEntityId: string
  samlAcsUrl: string
}

/** Adding a provider: which one, then what to do there and what to bring back. Or one that exists, as it is saved. */
export function ProviderDialog({
  open,
  provider,
  addresses,
  hasGitHub,
  onSaved,
  onClose,
}: {
  open: boolean
  provider?: SignInProvider
  addresses: Addresses
  /** GitHub signs in through the one GitHub App of the installation, so it is added once. */
  hasGitHub: boolean
  onSaved: (p: SignInProvider) => void
  onClose: () => void
}) {
  const [picked, setPicked] = useState<Preset>()
  const preset = provider ? presetOf(provider) : picked
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent size={preset ? 'lg' : 'md'} title={provider ? provider.name : preset ? `Set Up ${PRESETS.find((p) => p.id === preset)?.label}` : 'Add Provider'}>
        <DialogStep step={preset ?? 'which'}>
          {preset ? (
            <ProviderForm
              preset={preset}
              provider={provider}
              addresses={addresses}
              onBack={() => setPicked(undefined)}
              onCancel={onClose}
              onSaved={(p) => {
                onClose()
                onSaved(p)
              }}
            />
          ) : (
            <Which hasGitHub={hasGitHub} onPick={setPicked} />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

function Which({ hasGitHub, onPick }: { hasGitHub: boolean; onPick: (p: Preset) => void }) {
  const github = useQuery(githubQuery)
  // Why GitHub cannot be picked, if it cannot.
  const without = hasGitHub ? 'It is there already' : github.isSuccess && !github.data.app ? 'Needs a GitHub App first, in Sources' : undefined
  return (
    <div className="-mb-2">
      <PickList label="Provider">
        {PRESETS.map((p) => (
          <Pick
            key={p.id}
            mark={<ProviderMark preset={p.id} className="size-5" />}
            title={p.label}
            note={p.id === 'github' && without}
            disabled={p.id === 'github' && !!without}
            onPress={() => onPick(p.id)}
          />
        ))}
      </PickList>
    </div>
  )
}

function ProviderForm({
  preset,
  provider,
  addresses,
  onBack,
  onCancel,
  onSaved,
}: {
  preset: Preset
  provider?: SignInProvider
  addresses: Addresses
  onBack: () => void
  onCancel: () => void
  onSaved: (p: SignInProvider) => void
}) {
  const [f, setF] = useState(() => fieldsOf(preset, provider))
  const [shared, setShared] = useState(false)
  const tenant = useRef<HTMLInputElement>(null)
  const walk = useRef<HTMLFormElement>(null)
  // It starts with something to do elsewhere: at the top, not in the field that a new step gives the cursor to.
  useEffect(() => walk.current?.closest<HTMLElement>('[role=dialog]')?.focus({ preventScroll: true }), [])
  const save = useMutation({
    mutationFn: () => {
      const input = requestOf(preset, f, provider)
      return provider ? api.updateSignInProvider(provider.id, input) : api.createSignInProvider(input)
    },
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onSaved,
  })
  const set = (patch: Partial<ProviderFields>) => {
    setF((x) => ({ ...x, ...patch }))
    if (save.isError) save.reset()
  }
  const go = () => {
    if (preset === 'microsoft' && sharedTenant(f.tenant)) {
      setShared(true)
      tenant.current?.focus()
      return
    }
    save.mutate()
  }

  const secret = (
    <Field label="Client secret" htmlFor="sso-secret" wants={!f.secret.trim() && !provider?.hasSecret && 'Enter the secret'} hint={provider?.hasSecret && 'Empty keeps the one it has'}>
      <Input id="sso-secret" type="password" autoComplete="off" value={f.secret} onChange={(e) => set({ secret: e.target.value })} />
    </Field>
  )
  const clientId = (
    <Field label="Client ID" htmlFor="sso-client" wants={!f.clientId.trim() && 'Enter the ID'}>
      <Input id="sso-client" autoComplete="off" spellCheck={false} value={f.clientId} onChange={(e) => set({ clientId: e.target.value })} />
    </Field>
  )
  // Beside each other where they are pasted; a stored one is long, and is there to be read.
  const client = provider ? (
    <>
      {clientId}
      {secret}
    </>
  ) : (
    <Two>
      {clientId}
      {secret}
    </Two>
  )
  /** What the provider gives back, by what that provider calls it. */
  const given: Record<Preset, ReactNode> = {
    google: client,
    microsoft: (
      <>
        <Field label="Directory (tenant) ID" htmlFor="sso-tenant" wants={!f.tenant.trim() && 'Enter the ID'} error={shared && 'Everyone with a Microsoft account is in that one. Use the ID or the domain of your own.'}>
          <Input
            ref={tenant}
            id="sso-tenant"
            autoComplete="off"
            spellCheck={false}
            placeholder="00000000-0000-0000-0000-000000000000"
            aria-invalid={shared || undefined}
            value={f.tenant}
            onChange={(e) => {
              set({ tenant: e.target.value })
              setShared(false)
            }}
          />
        </Field>
        {client}
      </>
    ),
    okta: (
      <>
        <Field label="Okta domain" htmlFor="sso-okta" wants={!f.okta.trim() && 'Enter the domain'}>
          <Input id="sso-okta" autoComplete="off" spellCheck={false} placeholder="example.okta.com" value={f.okta} onChange={(e) => set({ okta: e.target.value })} />
        </Field>
        {client}
      </>
    ),
    keycloak: (
      <>
        <Two>
          <Field label="Keycloak address" htmlFor="sso-keycloak" wants={!f.keycloak.trim() && 'Enter the address'}>
            <Input id="sso-keycloak" autoComplete="off" spellCheck={false} placeholder="auth.example.com" value={f.keycloak} onChange={(e) => set({ keycloak: e.target.value })} />
          </Field>
          <Field label="Realm" htmlFor="sso-realm" wants={!f.realm.trim() && 'Enter the realm'}>
            <Input id="sso-realm" autoComplete="off" spellCheck={false} placeholder="master" value={f.realm} onChange={(e) => set({ realm: e.target.value })} />
          </Field>
        </Two>
        {client}
      </>
    ),
    github: null,
    oidc: (
      <>
        <Field label="Issuer" htmlFor="sso-issuer" wants={!f.issuer.trim() && 'Enter the issuer'} hint="What stands before /.well-known/openid-configuration">
          <Input id="sso-issuer" autoComplete="off" spellCheck={false} placeholder="https://auth.example.com" value={f.issuer} onChange={(e) => set({ issuer: e.target.value })} />
        </Field>
        {client}
      </>
    ),
    saml: (
      <div className="relative">
        <button type="button" onClick={() => set({ pasted: !f.pasted })} className="absolute top-0 right-0 text-body text-fg-muted transition-colors hover:text-fg">
          {f.pasted ? 'Use Its URL' : 'Paste XML'}
        </button>
        <Field label={`${provider ? 'Metadata ' : ''}${f.pasted ? 'XML' : 'URL'}`} htmlFor="sso-metadata" wants={f.pasted ? !f.metadata.trim() && !provider?.hasSamlMetadata && 'Paste the XML' : !f.metadataUrl.trim() && 'Enter the URL'} hint={f.pasted ? provider?.hasSamlMetadata && 'Empty keeps what it has' : provider && 'Read again on every save, for a renewed certificate'}>
          {f.pasted ? (
            <CodeField
              id="sso-metadata"
              lang="xml"
              placeholder="<EntityDescriptor …>"
              box="max-h-60 min-h-25"
              value={f.metadata}
              onChange={(e) => set({ metadata: e.target.value })}
            />
          ) : (
            <Input id="sso-metadata" inputMode="url" autoComplete="off" spellCheck={false} placeholder="https://idp.example.com/metadata" value={f.metadataUrl} onChange={(e) => set({ metadataUrl: e.target.value })} />
          )}
        </Field>
      </div>
    ),
  }
  const name = (
    <Field label="Name" htmlFor="sso-name" wants={!f.name.trim() && 'Enter a name'} hint={`The sign-in page says “Continue with ${f.name.trim() || '…'}”`}>
      <Input id="sso-name" maxLength={40} autoComplete="off" placeholder="Company account" value={f.name} onChange={(e) => set({ name: e.target.value })} />
    </Field>
  )
  const who = <Who preset={preset} fields={f} set={set} />
  const error = <FormError error={save.error} />
  if (provider)
    return (
      <Form onSend={go} className="flex flex-col gap-5">
        {name}
        {given[preset]}
        {who}
        {error}
        <DialogFooter>
          <DialogCancel onClick={onCancel} />
          <Button type="submit" variant="primary" loading={save.isPending}>
            Save
          </Button>
        </DialogFooter>
      </Form>
    )
  return (
    <Form ref={walk} onSend={go} className="flex flex-col gap-5">
      <Walk preset={preset} addresses={addresses} given={given[preset]} />
      {(preset === 'oidc' || preset === 'saml') && name}
      {who}
      {error}
      <DialogFooter
        aside={
          <span className="text-body text-fg-muted">
            <Ext href={GUIDE}>Guide</Ext>
          </span>
        }
      >
        <Button onClick={onBack}>Back</Button>
        <Button type="submit" variant="primary" loading={save.isPending}>
          Add Provider
        </Button>
      </DialogFooter>
    </Form>
  )
}

/** Two fields beside each other, below each other on a phone. */
const Two = ({ children }: { children: ReactNode }) => <div className="grid gap-x-3 gap-y-5 sm:grid-cols-2">{children}</div>

/** Who may sign in with it, and whether they need an invitation. */
function Who({ preset, fields: f, set }: { preset: Preset; fields: ProviderFields; set: (patch: Partial<ProviderFields>) => void }) {
  const { workspaces } = useWorkspace()
  return (
    <>
      <Field label="Email domains" htmlFor="sso-domains" hint={f.domains.trim() ? 'Nobody else can sign in with it' : 'Empty: everyone who has an account or an invitation'}>
        <Input id="sso-domains" autoComplete="off" spellCheck={false} placeholder="example.com" value={f.domains} onChange={(e) => set({ domains: e.target.value })} />
      </Field>
      {f.domains.trim() && (
        <div className="grid animate-expand grid-cols-[minmax(0,1fr)_132px] gap-3">
          <Field label="New people" htmlFor="sso-join" className={f.join ? undefined : 'col-span-2'}>
            <Select id="sso-join" value={f.join} onChange={(e) => set({ join: e.target.value })}>
              <option value="">Need an invitation</option>
              {workspaces.map((w) => (
                <option key={w.id} value={w.id}>
                  Join {w.name}
                </option>
              ))}
            </Select>
          </Field>
          {f.join && (
            <Field label="As" htmlFor="sso-role">
              <RoleSelect id="sso-role" value={f.role} onChange={(role) => set({ role })} />
            </Field>
          )}
        </div>
      )}
      {preset === 'oidc' && (
        <PickList label="Email addresses">
          <Tick on={f.trust} onChange={(trust) => set({ trust })} title="Trust its email addresses" note="Only if you decide who has an account there" />
        </PickList>
      )}
    </>
  )
}

/** The roles that signing in can give; an owner is made by a person. */
export function RoleSelect({ id, label, value, onChange }: { id?: string; label?: string; value: JoinRole; onChange: (role: JoinRole) => void }) {
  return (
    <Select id={id} aria-label={label} value={value} onChange={(e) => onChange(e.target.value as JoinRole)}>
      <option value="viewer">Viewer</option>
      <option value="member">Member</option>
      <option value="admin">Admin</option>
    </Select>
  )
}

/** Where Servera is registered with each provider, what it is given there, and what comes back. */
function Walk({ preset, addresses, given }: { preset: Preset; addresses: Addresses; given: ReactNode }) {
  const app = useQuery({ ...githubQuery, enabled: preset === 'github' }).data?.app
  const redirect = (text: ReactNode) => (
    <div className="flex flex-col gap-2.5 pb-2">
      <span>{text}</span>
      <CopyField value={addresses.redirectUri} label="Copy redirect URI" />
    </div>
  )
  const back = (text: ReactNode) => (
    <div className="flex flex-col gap-4">
      <span>{text}</span>
      {given}
    </div>
  )
  const steps: Record<Preset, ReactNode[]> = {
    google: [
      <>
        In Google Cloud, open <Ext href="https://console.cloud.google.com/apis/credentials">Credentials</Ext>, then Create credentials → OAuth client ID → Web application
      </>,
      redirect('Add this under Authorized redirect URIs'),
      back('Bring back what Google shows'),
    ],
    microsoft: [
      <>
        In Microsoft Entra, open <Ext href="https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade">App registrations</Ext>, then New registration
      </>,
      redirect('Choose Web as its platform, with this redirect URI'),
      back('Bring back the IDs from its Overview, and a new secret from Certificates & secrets'),
    ],
    okta: [
      <>In the Okta Admin Console, open Applications, then Create App Integration → OIDC → Web Application</>,
      redirect('Add this as its sign-in redirect URI'),
      back('Assign the people who may sign in, and bring back what Okta shows'),
    ],
    keycloak: [
      <>In your realm, open Clients, then Create client, with client authentication on</>,
      redirect('Add this under Valid redirect URIs'),
      back('Bring back the client’s ID, and its secret from the Credentials tab'),
    ],
    github: [
      redirect(
        <>
          In the {app ? <Ext href={app.permissionsUrl.replace(/\/permissions$/, '')}>GitHub App’s settings</Ext> : 'GitHub App’s settings'}, add this as a callback URL
        </>,
      ),
      <>Under {app ? <Ext href={app.permissionsUrl}>Permissions</Ext> : 'Permissions'}, set Account permissions → Email addresses to Read-only</>,
    ],
    oidc: [<>Register Servera with the provider as a web application</>, redirect('Give it this redirect URI'), back('Bring back what it shows')],
    saml: [
      <>Add Servera to the provider as a SAML application (in ADFS, a relying party trust)</>,
      <div className="flex flex-col gap-4 pb-2">
        <span>Give it these two</span>
        <Field label="Entity ID" htmlFor="sso-entity">
          <CopyField id="sso-entity" value={addresses.samlEntityId} label="Copy entity ID" />
        </Field>
        <Field label="ACS URL" htmlFor="sso-acs">
          <CopyField id="sso-acs" value={addresses.samlAcsUrl} label="Copy ACS URL" />
        </Field>
      </div>,
      <>Have it sign its assertions, and send the email address as the NameID or as mail</>,
      back('Bring back its metadata'),
    ],
  }
  return <Steps>{steps[preset]}</Steps>
}
