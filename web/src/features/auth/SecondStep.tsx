import { useMutation } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { OtpInput } from '@/components/ui/OtpInput'
import { api, errorMessage } from '@/lib/api'
import { AuthLayout, QuietButton } from './AuthLayout'
import { DoorForm } from './DoorForm'
import { LockedOut } from './LockedOut'
import { troubleOf } from './words'

/** The second step of signing in: six digits that go by themselves, or a recovery code. */
export function SecondStep({ challenge, email, onSignedIn, onBack }: { challenge: string; email: string; onSignedIn: () => Promise<void>; onBack: (why?: string) => void }) {
  const [by, setBy] = useState<'app' | 'recovery' | 'neither'>('app')
  const [code, setCode] = useState('')
  const send = async (code: string) => {
    await api.loginTwoStep({ challenge, code })
    await onSignedIn()
  }
  /** The password's answer is good for five minutes: after that the first step has to be done again. */
  const ranOut = (err: unknown) => {
    if (!errorMessage(err).includes('the sign-in expired')) return false
    onBack('That took a while. Enter your password again.')
    return true
  }
  const verify = useMutation({
    mutationFn: send,
    // The page shows a failure itself.
    meta: { silent: true },
    onError: (err) => {
      setCode('')
      ranOut(err)
    },
  })
  if (by === 'neither') return <LockedOut lost="codes" email={email} onBack={() => onBack()} />
  if (by === 'recovery') {
    return (
      <AuthLayout title="Use a Recovery Code">
        <DoorForm
          fields={[
            {
              name: 'code',
              label: 'Recovery code',
              autoComplete: 'off',
              autoCapitalize: 'none',
              spellCheck: false,
              autoFocus: true,
              placeholder: 'abcde-fghjk',
              className: 'font-mono tracking-wide',
              check: (v) => (v.replace(/[^a-z0-9]/gi, '').length < 10 ? 'A recovery code has ten letters and digits.' : undefined),
            },
          ]}
          button="Sign In"
          send={(v) => send(v.code.trim())}
          explain={(err) => {
            if (ranOut(err)) return undefined
            const t = troubleOf(err)
            return t.field === 'code' ? { ...t, text: 'This code is not right, or it was used before.' } : t
          }}
        />
        <Ways>
          <QuietButton onClick={() => setBy('app')}>Back</QuietButton>
          <QuietButton onClick={() => setBy('neither')}>Lost Your Codes?</QuietButton>
        </Ways>
      </AuthLayout>
    )
  }
  const trouble = verify.error && troubleOf(verify.error)
  return (
    <AuthLayout title="Enter Your Code" line="Six digits from your authenticator app.">
      <OtpInput
        id="door-code"
        autoFocus
        value={code}
        busy={verify.isPending}
        invalid={trouble?.field === 'code'}
        describedBy="door-code-error"
        onChange={(v) => {
          setCode(v)
          if (verify.isError) verify.reset()
        }}
        onComplete={(v) => !verify.isPending && verify.mutate(v)}
      />
      {/* The line keeps its height, so that a wrong code moves nothing. */}
      <p id="door-code-error" role="alert" className="mt-3 min-h-5 text-center text-caption text-balance text-danger">
        {trouble?.text}
      </p>
      <Ways>
        <QuietButton onClick={() => onBack()}>Back</QuietButton>
        <QuietButton
          onClick={() => {
            setBy('recovery')
            setCode('')
            verify.reset()
          }}
        >
          Use a Recovery Code
        </QuietButton>
      </Ways>
    </AuthLayout>
  )
}

const Ways = ({ children }: { children: ReactNode }) => <div className="mt-6 flex justify-center gap-4">{children}</div>
