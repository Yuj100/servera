import { useMutation } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { FormError } from '@/components/ui/FormError'
import { OtpInput } from '@/components/ui/OtpInput'
import { Skeleton } from '@/components/ui/Skeleton'
import { api, errorMessage } from '@/lib/api'
import { useCopy } from '@/lib/clipboard'
import { noIdentity } from '@/lib/identity'
import { Identity } from '../Identity'
import { useProgress } from '../useKept'

export type TwoStepAsk = 'on' | 'off' | 'codes'

const TITLES: Record<TwoStepAsk, { title: string; description: string }> = {
  on: { title: 'Two-Step Sign-In', description: 'Add this to an authenticator app, then enter its code.' },
  off: { title: 'Turn Off Two-Step Sign-In?', description: 'Your password alone signs you in again. Your other browsers are signed out.' },
  codes: { title: 'New Recovery Codes', description: 'The codes you have now stop working.' },
}

/**
 * The second step of signing in (ADR 0034): turning it on with an authenticator app, off with the
 * password and a code, and its recovery codes, which are shown once and so are not closed by accident.
 */
export function TwoStepDialog({ open, ask, onClose, onChanged }: { open: boolean; ask?: TwoStepAsk; onClose: () => void; onChanged: () => void }) {
  const [codes, setCodes] = useProgress<string[]>(open)
  const got = (c: string[]) => {
    setCodes(c)
    onChanged()
  }
  const text = codes
    ? { title: 'Save Recovery Codes', description: 'Each signs you in once when you do not have your phone. They are not shown again.' }
    : ask && TITLES[ask]
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && !codes && onClose()}>
      {ask && text && (
        <DialogContent title={text.title} description={text.description} hideClose={!!codes}>
          {codes ? (
            <Codes codes={codes} onDone={onClose} />
          ) : ask === 'on' ? (
            <SetUp onCodes={got} onClose={onClose} />
          ) : (
            <Confirm
              ask={ask}
              onClose={onClose}
              onCodes={got}
              onOff={() => {
                onChanged()
                onClose()
              }}
            />
          )}
        </DialogContent>
      )}
    </DialogRoot>
  )
}

function SetUp({ onCodes, onClose }: { onCodes: (codes: string[]) => void; onClose: () => void }) {
  const setup = useMutation({
    mutationFn: api.twoStepSetup,
    // The dialog shows a failure itself.
    meta: { silent: true },
  })
  const { mutate: start } = setup
  useEffect(() => start(), [start])
  // A phone cannot scan its own screen: its authenticator app is opened with a link instead.
  const [onPhone] = useState(() => window.matchMedia('(pointer: coarse) and (max-width: 640px)').matches)
  const [byHand, setByHand] = useState(onPhone)
  const [code, setCode] = useState('')
  const enable = useMutation({
    mutationFn: api.twoStepEnable,
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => onCodes(r.recoveryCodes),
  })
  const s = setup.data
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (code.length === 6) enable.mutate(code)
      }}
    >
      <div className="flex min-h-[196px] items-center justify-center">
        {setup.error ? (
          <ErrorState message={errorMessage(setup.error)} onRetry={() => start()} />
        ) : !s ? (
          <Skeleton className="size-[196px] rounded-card" />
        ) : byHand ? (
          <div className="flex w-full flex-col items-center gap-5">
            {onPhone && <Button onClick={() => window.location.assign(s.uri)}>Open Authenticator App</Button>}
            <div className="w-full">
              <CopyField value={s.secret} label="Copy the key" />
              <p className="mt-2 text-caption text-fg-muted">{s.account} · time-based, 6 digits</p>
            </div>
          </div>
        ) : (
          // The server draws the code: the key never goes to a QR service.
          <div className="size-[196px] overflow-hidden rounded-card bg-white p-2" role="img" aria-label="QR code for an authenticator app" dangerouslySetInnerHTML={{ __html: s.qr }} />
        )}
      </div>
      <div className="mx-auto mt-6 max-w-[336px]">
        <OtpInput
          // Made anew when the key is there, which gives it the focus.
          key={s ? 'ready' : 'waiting'}
          id="two-step-code"
          autoFocus={!!s && !onPhone}
          value={code}
          invalid={enable.isError}
          disabled={!s}
          onChange={(v) => {
            setCode(v)
            if (enable.isError) enable.reset()
          }}
          onComplete={(c) => !enable.isPending && enable.mutate(c)}
        />
        {enable.error && (
          <p role="alert" className="mt-2.5 text-center text-caption text-danger">
            {errorMessage(enable.error)}
          </p>
        )}
      </div>
      <DialogFooter>
        <Button variant="ghost" className="mr-auto -ml-4" disabled={!s} onClick={() => setByHand((b) => !b)}>
          {byHand ? 'Show QR Code' : 'Enter Key by Hand'}
        </Button>
        <Button onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" variant="primary" loading={enable.isPending} disabled={code.length !== 6}>
          Turn On
        </Button>
      </DialogFooter>
    </form>
  )
}

/** The password and a current code, for what a stolen browser must not be able to do. */
function Confirm({ ask, onClose, onCodes, onOff }: { ask: 'off' | 'codes'; onClose: () => void; onCodes: (codes: string[]) => void; onOff: () => void }) {
  const [identity, setIdentity] = useState(noIdentity)
  const run = useMutation({
    mutationFn: async () => (ask === 'codes' ? (await api.twoStepRecoveryCodes(identity)).recoveryCodes : void (await api.twoStepDisable(identity))),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (codes) => (codes ? onCodes(codes) : onOff()),
  })
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (identity.password && identity.code.trim()) run.mutate()
      }}
    >
      <Identity value={identity} onChange={setIdentity} />
      <FormError error={run.error} />
      <DialogFooter>
        <Button onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" variant={ask === 'off' ? 'danger' : 'primary'} loading={run.isPending} disabled={!identity.password || !identity.code.trim()}>
          {ask === 'off' ? 'Turn Off' : 'Make New Codes'}
        </Button>
      </DialogFooter>
    </form>
  )
}

function Codes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const text = `Servera recovery codes (${window.location.host})\nEach works once, instead of a code from your authenticator app.\n\n${codes.join('\n')}\n`
  const { copied, copy } = useCopy(text)
  const download = () => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    a.download = `servera-recovery-codes-${window.location.hostname}.txt`
    a.click()
    URL.revokeObjectURL(a.href)
  }
  return (
    <>
      <ul className="grid grid-cols-2 gap-y-2 rounded-card bg-[var(--field)] py-5 text-center font-mono text-lead">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <DialogFooter>
        <span className="mr-auto flex gap-2">
          <DoneButton done={copied} doneLabel="Copied" onClick={copy}>
            Copy
          </DoneButton>
          <Button icon={<Download className="size-4" />} onClick={download}>
            Download
          </Button>
        </span>
        <Button variant="primary" onClick={onDone}>
          I Saved Them
        </Button>
      </DialogFooter>
    </>
  )
}
