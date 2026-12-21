import { useQuery } from '@tanstack/react-query'
import { Field, Input } from '@/components/ui/Input'
import type { noIdentity } from '@/lib/identity'
import { meQuery } from '@/lib/queries'

/**
 * What confirms an upgrade: the password, and a current code too when two-step sign-in is on (the
 * server asks for both, as it does to turn two-step sign-in off).
 */
export function Identity({ value, onChange }: { value: typeof noIdentity; onChange: (v: typeof noIdentity) => void }) {
  const me = useQuery(meQuery)
  return (
    <div className="flex flex-col gap-3 text-left">
      <Field label="Password" htmlFor="upgrade-password">
        <Input
          id="upgrade-password"
          type="password"
          autoComplete="current-password"
          value={value.password}
          onChange={(e) => onChange({ ...value, password: e.target.value })}
        />
      </Field>
      {me.data?.user.twoStep && (
        <Field label="Code from your app, or a recovery code" htmlFor="upgrade-code">
          <Input
            id="upgrade-code"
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
