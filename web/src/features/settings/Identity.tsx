import { useQuery } from '@tanstack/react-query'
import { Field, Input } from '@/components/ui/Input'
import type { noIdentity } from '@/lib/identity'
import { meQuery } from '@/lib/queries'

/**
 * What confirms something that a stolen browser must not be able to do: the password, and a current
 * code too when two-step sign-in is on. The server asks for both.
 */
export function Identity({ value, onChange }: { value: typeof noIdentity; onChange: (v: typeof noIdentity) => void }) {
  const me = useQuery(meQuery)
  return (
    <div className="flex flex-col gap-5 text-left">
      <Field label="Password" htmlFor="identity-password" wants={!value.password && 'Enter your password'}>
        <Input
          id="identity-password"
          type="password"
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
