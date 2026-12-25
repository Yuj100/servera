import { useQuery } from '@tanstack/react-query'
import { Field, Input } from '@/components/ui/Input'
import type { noIdentity } from '@/lib/identity'
import { meQuery } from '@/lib/queries'

/**
 * The password, and a current code too when two-step sign-in is on. By itself it stands only where nothing
 * else will do, since a way into the account changes (ADR 0130): a new password, another email address, one
 * more passkey. Every other step that has to be confirmed uses Confirm.
 */
export function Identity({ value, onChange, autoFocus }: { value: typeof noIdentity; onChange: (v: typeof noIdentity) => void; autoFocus?: boolean }) {
  const me = useQuery(meQuery)
  return (
    <div className="flex flex-col gap-5 text-left">
      <Field label="Password" htmlFor="identity-password" wants={!value.password && 'Enter your password'}>
        <Input
          id="identity-password"
          type="password"
          autoFocus={autoFocus}
          autoComplete="current-password"
          value={value.password}
          onChange={(e) => onChange({ ...value, password: e.target.value })}
        />
      </Field>
      {me.data?.user.twoStep && (
        <Field label="Code from your app, or a recovery code" htmlFor="identity-code" wants={!value.code.trim() && 'Enter a code'}>
          <Input
            id="identity-code"
            autoComplete="one-time-code"
            spellCheck={false}
            className="font-mono"
            value={value.code}
            onChange={(e) => onChange({ ...value, code: e.target.value })}
          />
        </Field>
      )}
    </div>
  )
}
