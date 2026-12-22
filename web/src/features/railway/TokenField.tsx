import { Input } from '@/components/ui/Input'
import { Ext } from '@/components/ui/Steps'

/** The token that reads a Railway account, with the place to make one, and what becomes of it. */
export function TokenField({
  value,
  onChange,
  error,
  note,
  autoFocus,
}: {
  value: string
  onChange: (v: string) => void
  error?: string
  note: string
  autoFocus?: boolean
}) {
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-baseline justify-between gap-3 text-body">
        <label htmlFor="railway-token" className="font-medium">
          Railway token
        </label>
        <Ext href="https://railway.com/account/tokens">Create One</Ext>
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
