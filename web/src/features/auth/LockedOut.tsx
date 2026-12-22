import { Fragment } from 'react'
import { DoneButton } from '@/components/ui/DoneButton'
import { useCopy } from '@/lib/clipboard'
import { AuthLayout, QuietButton } from './AuthLayout'
import { resetCommand } from './words'

const LOST = {
  password: { title: 'Reset Your Password', line: 'Run this on the server, or ask someone who can. It prints a new one and removes your passkeys.' },
  codes: { title: 'Lost Your Codes?', line: 'Run this on the server, or ask someone who can. It turns two-step sign-in off and removes your passkeys.' },
}

/** The way back in: a command for the server, with the account already in it. */
export function LockedOut({ lost, email, onBack }: { lost: keyof typeof LOST; email: string; onBack: () => void }) {
  const command = resetCommand(lost, email)
  const { copied, copy } = useCopy(command)
  return (
    <AuthLayout {...LOST[lost]}>
      <code className="block rounded-card bg-[var(--field)] px-4 py-3.5 text-caption leading-relaxed [overflow-wrap:anywhere] select-all">
        {/* Broken between its words, not at the hyphens in them. */}
        {command.split(' ').map((word, i) => (
          <Fragment key={i}>
            {i > 0 && ' '}
            <span className="inline-block max-w-full">{word}</span>
          </Fragment>
        ))}
      </code>
      <DoneButton variant="primary" size="lg" className="mt-5 w-full" done={copied} doneLabel="Copied" onClick={copy}>
        Copy Command
      </DoneButton>
      <div className="mt-6 flex justify-center">
        <QuietButton onClick={onBack}>Back to Sign In</QuietButton>
      </div>
    </AuthLayout>
  )
}
