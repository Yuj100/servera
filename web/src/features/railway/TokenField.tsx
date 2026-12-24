import { Input } from '@/components/ui/Input'
import { Ext } from '@/components/ui/Steps'
import { useWants } from '@/components/ui/wants'

/** The token that reads an account on Railway, or the key of a Dokploy, with the place to make one, and what becomes of it. */
export function TokenField({
  label = 'Railway token',
  create = 'https://railway.com/account/tokens',
  wants = 'Paste the token',
  value,
  onChange,
  error: given,
  note,
  autoFocus,
}: {
  label?: string
  /** Where one is made; empty where that is not known. */
  create?: string
  wants?: string
  value: string
  onChange: (v: string) => void
  error?: string
  note: string
  autoFocus?: boolean
}) {
  const { at, said } = useWants(!value.trim() && wants)
  const error = given ?? said
  return (
    <div {...at} className="flex flex-col gap-2">
      <div className="flex items-baseline justify-between gap-3 text-body">
        <label htmlFor="railway-token" className="font-medium">
          {label}
        </label>
        {create && <Ext href={create}>Create One</Ext>}
      </div>
      <Input
        id="railway-token"
        type="password"
        autoComplete="off"
        autoFocus={autoFocus}
        spellCheck={false}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-invalid={!!error}
        aria-describedby="railway-token-note"
      />
      <p id="railway-token-note" role={error ? 'alert' : undefined} className={error ? 'text-caption text-danger' : 'text-caption text-fg-muted'}>
        {error ?? note}
      </p>
    </div>
  )
}

/** Where a Dokploy is opened. */
export function AddressField({ value, onChange, plain, autoFocus }: { value: string; onChange: (v: string) => void; /** The address that was refused, as it is plain HTTP on the internet. */ plain?: string; autoFocus?: boolean }) {
  const { at, said } = useWants(!value.trim() && 'Enter the address you open Dokploy at')
  return (
    <div {...at} className="flex flex-col gap-2">
      <label htmlFor="dokploy-address" className="text-body font-medium">
        Dokploy address
      </label>
      <Input
        id="dokploy-address"
        inputMode="url"
        autoComplete="off"
        autoCapitalize="off"
        autoFocus={autoFocus}
        spellCheck={false}
        placeholder="https://dokploy.example.com"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-invalid={!!said || !!plain}
        aria-describedby={said || plain ? 'dokploy-address-note' : undefined}
      />
      {said && (
        <p id="dokploy-address-note" role="alert" className="text-caption text-danger">
          {said}
        </p>
      )}
      {plain && !said && (
        <div id="dokploy-address-note" role="alert" className="text-caption text-pretty text-fg-muted">
          <p className="text-danger">The project’s passwords would cross the internet unencrypted. Give Dokploy a domain with HTTPS first:</p>
          <ol className="mt-2 flex list-decimal flex-col gap-1 pl-4">
            <li>At your DNS provider, add an A record for a name such as dokploy.example.com that points to {/^[\d.]+$/.test(new URL(plain).hostname) ? new URL(plain).hostname : 'the IP address of its server'}</li>
            <li>
              In Dokploy, open <Ext href={new URL('/dashboard/settings/server', plain).href}>Settings → Web Server</Ext>
            </li>
            <li>Under Server Domain, enter that name and your email, turn HTTPS on, choose Let’s Encrypt and save</li>
            <li>Once Dokploy opens at https:// with that name, enter it here</li>
          </ol>
        </div>
      )}
    </div>
  )
}
