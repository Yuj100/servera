import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Download, ImagePlus, KeyRound, Laptop, Smartphone } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { GitHubMark } from '@/components/ServiceIcon'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyButton } from '@/components/ui/CopyButton'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { ErrorState } from '@/components/ui/EmptyState'
import { Field, Input } from '@/components/ui/Input'
import { OtpInput } from '@/components/ui/OtpInput'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Spinner } from '@/components/ui/Spinner'
import { api, errorMessage } from '@/lib/api'
import { useCopy } from '@/lib/clipboard'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { squareLogo } from '@/lib/logo'
import { signInStartURL } from '@/lib/signIn'
import { useFlash } from '@/lib/motion'
import { keys, meQuery } from '@/lib/queries'
import type { AccountSecurity } from '@/lib/types'
import { Dot, Initials, MoreRow, Section, SettingGroup, SettingRow, listClass } from '@/components/OldPane'
import { DevicesCard } from './DevicesCard'


/** Your account (ADR 0034): who you are, two-step sign-in, the password, and where you are signed in. */
export function AccountSection() {
  return (
    <div className="flex flex-col gap-10">
      <Profile />
      <SettingGroup title="Security">
        <TwoStepCard />
        <PasswordCard />
        <ProviderRows />
      </SettingGroup>
      <SessionsCard />
      <DevicesCard />
    </div>
  )
}

/** The name the account shows to the people it works with, and the address it signs in with. */
function Profile() {
  const qc = useQueryClient()
  const me = useQuery(meQuery)
  const user = me.data?.user
  const [name, setName] = useState<string | null>(null)
  const value = name ?? user?.name ?? ''
  const [saved, flashSaved] = useFlash(1800)
  const save = useMutation({
    mutationFn: () => api.updateMe({ name: value.trim() }),
    onSuccess: async () => {
      await qc.invalidateQueries({ queryKey: keys.me })
      setName(null)
      flashSaved()
    },
    onError: () => setName(null),
  })
  if (!user) return <SkeletonRows rows={2} />
  const commit = () => {
    if (!value.trim()) return setName(null)
    if (value.trim() !== user.name) save.mutate()
  }
  return (
    <SettingGroup>
      <SettingRow
        lead={<AvatarPicker name={value || user.email} avatar={user.avatar} />}
        title="Name"
        description="What the people in your workspaces see, on members and invitations."
      >
        <form
          className="relative w-72"
          onSubmit={(e) => {
            e.preventDefault()
            commit()
          }}
        >
          <Input aria-label="Name" maxLength={80} autoComplete="name" value={value} onChange={(e) => setName(e.target.value)} onBlur={commit} className="pr-9" />
          <span className="pointer-events-none absolute inset-y-0 right-3 flex items-center">
            {save.isPending ? <Spinner className="size-3.5" /> : saved && <Check className="size-4 text-success animate-pop" aria-label="Saved" />}
          </span>
        </form>
      </SettingRow>
      <SettingRow title="Email" description="You sign in with it. Ask the installation's administrator to change it.">
        <span className="text-body text-fg-muted">{user.email}</span>
      </SettingRow>
    </SettingGroup>
  )
}

/**
 * The account's picture (ADR 0084): a click picks an image, cropped to a square from its centre;
 * Change on hover, Remove under it. Without one, the initials.
 */
function AvatarPicker({ name, avatar }: { name: string; avatar?: string }) {
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const done = () => {
    // The account, and every workspace's members and log, where the picture shows too.
    void qc.invalidateQueries({ queryKey: keys.me })
    void qc.invalidateQueries({ queryKey: keys.everyWorkspace })
  }
  const put = useMutation({
    mutationFn: async (file: File) => api.setAvatar(await squareLogo(file, 'image/jpeg')),
    onSuccess: done,
    onError: (e) => toast.error(errorMessage(e)),
  })
  const del = useMutation({ mutationFn: api.deleteAvatar, onSuccess: done })
  return (
    <div className="flex shrink-0 flex-col items-center gap-1.5">
      <button
        type="button"
        onClick={() => input.current?.click()}
        aria-label={avatar ? 'Change your picture' : 'Upload a picture'}
        className="group relative size-12 overflow-hidden rounded-full"
      >
        <Initials name={name} src={avatar} className="size-12 text-body" />
        <span className="absolute inset-0 flex items-center justify-center bg-black/55 text-micro font-medium text-white opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
          {avatar ? 'Change' : <ImagePlus className="size-4" />}
        </span>
        {put.isPending && (
          <span className="absolute inset-0 flex items-center justify-center bg-surface/80">
            <Spinner className="size-4" />
          </span>
        )}
      </button>
      {avatar && (
        <button type="button" className="text-micro text-fg-subtle transition-colors hover:text-fg disabled:opacity-50" disabled={del.isPending} onClick={() => del.mutate()}>
          Remove
        </button>
      )}
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/gif,image/avif,image/heic"
        className="hidden"
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) put.mutate(f)
        }}
      />
    </div>
  )
}

// ---- two-step sign-in ----------------------------------------------------------------------------

/** Turns two-step sign-in on or off. */
export function TwoStepCard() {
  const qc = useQueryClient()
  const sec = useQuery({ queryKey: keys.accountSecurity, queryFn: api.accountSecurity })
  const [codes, setCodes] = useState<string[]>()
  const [confirm, setConfirm] = useState<'disable' | 'codes'>()
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.accountSecurity })
    void qc.invalidateQueries({ queryKey: keys.me })
    void qc.invalidateQueries({ queryKey: keys.needs })
  }

  return (
    // One setting among the account's: its row, and under it, while it is being set up, the steps.
    <div className="border-b border-border last:border-b-0">
      {sec.isPending ? (
        <div className="py-6">
          <SkeletonRows rows={1} />
        </div>
      ) : sec.isError ? (
        <div className="py-6">
          <ErrorState message={errorMessage(sec.error)} onRetry={() => void sec.refetch()} />
        </div>
      ) : codes ? (
        <div className="py-6">
          <RecoveryCodes codes={codes} onDone={() => setCodes(undefined)} />
        </div>
      ) : sec.data.twoStep ? (
        <SettingRow
          className="border-b-0"
          title={
            <span className="flex items-center gap-2.5">
              Two-step sign-in
              <span className="flex items-center gap-1.5 text-caption font-normal text-success">
                <Dot tone="success" />
                On
              </span>
            </span>
          }
          description={
            <span className={cn(sec.data.recoveryCodesLeft <= 3 && 'text-warning')}>
              {sec.data.enabledAt && `On since ${relativeTime(sec.data.enabledAt)} · `}
              {sec.data.recoveryCodesLeft} of 10 recovery codes left
              {sec.data.recoveryCodesLeft <= 3 && ': make new ones before they run out'}
            </span>
          }
        >
          <Button variant="ghost" onClick={() => setConfirm('disable')}>
            Turn Off
          </Button>
          <Button onClick={() => setConfirm('codes')}>New Recovery Codes</Button>
        </SettingRow>
      ) : (
        <SetUp
          onEnabled={(c) => {
            setCodes(c)
            refresh()
          }}
        />
      )}
      <ConfirmIdentity
        open={confirm !== undefined}
        mode={confirm}
        onClose={() => setConfirm(undefined)}
        onDone={(c) => {
          setConfirm(undefined)
          if (c) setCodes(c)
          else toast.success('Two-step sign-in is off. Your other sessions were signed out.')
          refresh()
        }}
      />
    </div>
  )
}

function SetUp({ onEnabled }: { onEnabled: (codes: string[]) => void }) {
  const setup = useMutation({
    mutationFn: api.twoStepSetup,
    // The row shows a failure itself.
    meta: { silent: true },
  })
  const [code, setCode] = useState('')
  const enable = useMutation({
    mutationFn: (c: string) => api.twoStepEnable(c),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (r) => onEnabled(r.recoveryCodes),
  })
  const s = setup.data
  if (!s) {
    return (
      <SettingRow
        className="border-b-0"
        title={
          <span className="flex items-center gap-2.5">
            Two-step sign-in
            <span className="flex items-center gap-1.5 text-caption font-normal text-warning">
              <Dot tone="warning" />
              Off
            </span>
          </span>
        }
        description={
          setup.error ? (
            <span className="text-danger">{errorMessage(setup.error)}</span>
          ) : (
            'A password alone signs in. Add a code from an authenticator app on your phone (1Password, Google Authenticator, Authy…).'
          )
        }
      >
        <Button variant="primary" loading={setup.isPending} onClick={() => setup.mutate()}>
          Set Up
        </Button>
      </SettingRow>
    )
  }
  return (
    <div className="flex gap-6 py-6">
      {/* The code is drawn on this server: the secret never goes to a QR service. */}
      <div className="size-[168px] shrink-0 overflow-hidden rounded-card bg-white p-1.5" role="img" aria-label="QR code for your authenticator app" dangerouslySetInnerHTML={{ __html: s.qr }} />
      <form
        className="flex min-w-0 flex-1 flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (code.length === 6) enable.mutate(code)
        }}
      >
        <ol className="flex flex-col gap-1.5 text-body text-fg-muted">
          <li>
            <span className="font-medium text-fg">1.</span> Scan the code with your authenticator app.
          </li>
          <li>
            <span className="font-medium text-fg">2.</span> Enter the six-digit code it shows.
          </li>
        </ol>
        <details className="text-caption text-fg-muted">
          <summary className="cursor-pointer hover:text-fg">Cannot scan? Enter the key instead</summary>
          <div className="mt-2 flex items-center gap-1.5">
            <code className="rounded-control bg-surface-3 px-2 py-1 font-mono text-caption tracking-wider text-fg">{s.secret.match(/.{1,4}/g)?.join(' ')}</code>
            <CopyButton value={s.secret} label="Copy the key" />
          </div>
          <p className="mt-1">Account: {s.account} · time-based, 6 digits</p>
        </details>
        <div className="mt-auto flex flex-col gap-3">
          <div className="max-w-[300px]">
            <OtpInput
              id="two-step-code"
              autoFocus
              value={code}
              invalid={enable.isError}
              onChange={(v) => {
                setCode(v)
                if (enable.isError) enable.reset()
              }}
              onComplete={(c) => !enable.isPending && enable.mutate(c)}
            />
          </div>
          <Button type="submit" variant="primary" className="h-9 w-fit" loading={enable.isPending} disabled={code.length !== 6}>
            Turn On
          </Button>
        </div>
        {enable.error && <p className="text-caption text-danger">{errorMessage(enable.error)}</p>}
      </form>
    </div>
  )
}

/** Recovery codes, shown once: each opens the account once when the phone is not at hand. */
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const text = `Servera recovery codes (${window.location.host})\nEach works once, instead of a code from your authenticator app.\n\n${codes.join('\n')}\n`
  const { copied, copy } = useCopy(text)
  return (
    <div>
      <p className="flex items-center gap-2.5 text-lead font-medium">
        <Dot tone="change" />
        Save your recovery codes
      </p>
      <p className="mt-1 text-body text-fg-muted">
        If you lose your phone, each code signs you in once. They are shown only now: keep them in a password manager or on
        paper, not on this server.
      </p>
      <ul className="mt-4 grid max-w-[480px] grid-cols-2 gap-x-6 gap-y-1.5 rounded-card bg-surface-2 px-5 py-4 font-mono text-lead tracking-wide">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="mt-4 flex items-center gap-2">
        <Button
          size="sm"
          variant="outline"
          className="bg-transparent"
          icon={copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
          onClick={copy}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button
          size="sm"
          variant="outline"
          className="bg-transparent"
          icon={<Download className="size-3.5" />}
          onClick={() => {
            const a = document.createElement('a')
            a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
            a.download = `servera-recovery-codes-${window.location.hostname}.txt`
            a.click()
            URL.revokeObjectURL(a.href)
          }}
        >
          Download
        </Button>
        <Button size="sm" variant="primary" className="ml-auto" onClick={onDone}>
          I Saved Them
        </Button>
      </div>
    </div>
  )
}

/** Turning two-step sign-in off, or new recovery codes: the password and a current code. */
function ConfirmIdentity({
  open,
  mode,
  onClose,
  onDone,
}: {
  open: boolean
  mode?: 'disable' | 'codes'
  onClose: () => void
  onDone: (codes?: string[]) => void
}) {
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const run = useMutation({
    mutationFn: async () => {
      if (mode === 'codes') return (await api.twoStepRecoveryCodes({ password, code })).recoveryCodes
      await api.twoStepDisable({ password, code })
      return undefined
    },
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (c) => {
      setPassword('')
      setCode('')
      onDone(c)
    },
  })
  return (
    <DialogRoot
      open={open}
      onOpenChange={(o) => {
        if (!o) {
          run.reset()
          onClose()
        }
      }}
    >
      <DialogContent
        title={mode === 'codes' ? 'New recovery codes' : 'Turn off two-step sign-in?'}
        description={
          mode === 'codes'
            ? 'The codes you have now stop working, and ten new ones are shown once.'
            : 'A password alone will sign in again, and your other sessions are signed out.'
        }
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            run.mutate()
          }}
        >
          <Field label="Password" htmlFor="confirm-password">
            <Input id="confirm-password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </Field>
          <Field label="Code from your app, or a recovery code" htmlFor="confirm-code">
            <Input id="confirm-code" autoComplete="one-time-code" className="font-mono" value={code} onChange={(e) => setCode(e.target.value)} />
          </Field>
          {run.error && <ErrorState message={errorMessage(run.error)} />}
          <DialogFooter>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" variant={mode === 'codes' ? 'primary' : 'danger'} loading={run.isPending} disabled={!password || !code.trim()}>
              {mode === 'codes' ? 'Make New Codes' : 'Turn Off'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogRoot>
  )
}

// ---- password ----------------------------------------------------------------------------------------

function PasswordCard() {
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [again, setAgain] = useState('')
  const mismatch = again.length > 0 && again !== next
  const short = next.length > 0 && next.length < 12
  const reset = () => {
    setCurrent('')
    setNext('')
    setAgain('')
    change.reset()
  }
  const change = useMutation({
    mutationFn: () => api.changePassword({ current, new: next }),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: () => {
      setOpen(false)
      reset()
      toast.success('Password changed. Your other sessions were signed out.')
      void qc.invalidateQueries({ queryKey: keys.accountSecurity })
    },
  })
  return (
    <>
      <SettingRow title="Password" description="At least 12 characters. Changing it signs you out everywhere but here.">
        <Button onClick={() => setOpen(true)}>Change Password</Button>
      </SettingRow>
      <DialogRoot
        open={open}
        onOpenChange={(o) => {
          setOpen(o)
          if (!o) reset()
        }}
      >
        <DialogContent title="Change your password" description="Your other sessions are signed out; this browser stays signed in.">
          <form
            id="password-form"
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              change.mutate()
            }}
          >
            {/* For password managers: the account this password belongs to. */}
            <input type="text" name="username" autoComplete="username" value={qc.getQueryData<{ user: { email: string } }>(keys.me)?.user.email ?? ''} readOnly hidden />
            <Field label="Current password" htmlFor="pw-current">
              <Input id="pw-current" type="password" autoComplete="current-password" autoFocus value={current} onChange={(e) => setCurrent(e.target.value)} />
            </Field>
            <Field label="New password" htmlFor="pw-new" error={short ? 'At least 12 characters' : undefined}>
              <Input id="pw-new" type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
            </Field>
            <Field label="New password again" htmlFor="pw-again" error={mismatch ? 'Not the same' : undefined}>
              <Input id="pw-again" type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
            </Field>
            {change.error && <ErrorState message={errorMessage(change.error)} />}
          </form>
          <DialogFooter>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" form="password-form" variant="primary" loading={change.isPending} disabled={!current || next.length < 12 || next !== again}>
              Change Password
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </>
  )
}

// ---- sessions ------------------------------------------------------------------------------------------

/** "Chrome on macOS" from a user agent; the raw string is the title. */
function deviceName(ua: string): string {
  if (!ua) return 'Unknown browser'
  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /Firefox\//.test(ua)
      ? 'Firefox'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Safari\//.test(ua)
          ? 'Safari'
          : /curl\//.test(ua)
            ? 'curl'
            : 'A browser'
  const os = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Mac OS X|Macintosh/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  return os ? `${browser} on ${os}` : browser
}

/**
 * The installation's identity providers (ADR 0065). An account with two-step sign-in, or an
 * administrator's, is connected to one here, signed in, never by a provider claiming its address.
 */
function ProviderRows() {
  const sec = useQuery({ queryKey: keys.accountSecurity, queryFn: api.accountSecurity })
  // A connection that failed comes back here with why: said once, then dropped from the address.
  useEffect(() => {
    const u = new URL(window.location.href)
    const why = u.searchParams.get('sso_error')
    if (!why) return
    toast.error(why)
    u.searchParams.delete('sso_error')
    window.history.replaceState(window.history.state, '', u.pathname + u.search + u.hash)
  }, [])
  const providers = (sec.data as AccountSecurity | undefined)?.providers ?? []
  return providers.map((p) => (
    <SettingRow
      key={p.id}
      lead={
        p.kind === 'github' ? (
          <GitHubMark className="size-5 text-fg" />
        ) : (
          <KeyRound className="size-5 text-fg-muted" aria-hidden />
        )
      }
      title={p.name}
    >
      {p.connected ? (
        <span className="inline-flex items-center gap-1.5 text-body text-fg-muted">
          <Check className="size-4 text-success" aria-hidden />
          Connected
        </span>
      ) : (
        <Button size="sm" onClick={() => window.location.assign(signInStartURL(p.id, '/settings/you'))}>
          Connect
        </Button>
      )}
    </SettingRow>
  ))
}

function SessionsCard() {
  const qc = useQueryClient()
  const sec = useQuery({ queryKey: keys.accountSecurity, queryFn: api.accountSecurity })
  const [confirmOthers, setConfirmOthers] = useState(false)
  const end = useMutation({
    mutationFn: api.endSession,
    onSuccess: (_r, id) => {
      toast.success(id === 'others' ? 'Signed out everywhere else' : 'Session signed out')
      setConfirmOthers(false)
      void qc.invalidateQueries({ queryKey: keys.accountSecurity })
    },
  })
  // This browser first, then the most recently active; a long list shows its first five.
  const list = [...((sec.data as AccountSecurity | undefined)?.sessions ?? [])].sort(
    (a, b) => Number(b.current) - Number(a.current) || b.lastSeenAt.localeCompare(a.lastSeenAt),
  )
  const others = list.filter((s) => !s.current).length
  const [all, setAll] = useState(false)
  const shown = all ? list : list.slice(0, 5)
  return (
    <Section
      title="Sessions"
      count={list.length || undefined}
      info="Browsers signed in to this installation. Signing in from the command line makes an API token instead, listed under API Tokens."
      action={
        others > 0 && (
          <Button size="sm" onClick={() => setConfirmOthers(true)}>
            Sign Out Everywhere Else
          </Button>
        )
      }
    >
      {sec.isPending ? (
        <SkeletonRows rows={2} />
      ) : (
        <ul className={listClass}>
          {shown.map((s) => {
            const Icon = /iPhone|Android/.test(s.userAgent) ? Smartphone : Laptop
            return (
              <li key={s.id} className="flex items-center gap-3.5 px-3 py-3 transition-colors hover:bg-surface-2/60">
                <Icon className="size-[18px] shrink-0 text-fg-muted" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-body font-medium" title={s.userAgent}>
                    {deviceName(s.userAgent)}
                  </p>
                  <p className="truncate text-caption text-fg-muted">
                    {s.ip || 'unknown address'} · signed in {relativeTime(s.createdAt)}
                  </p>
                </div>
                <span className="flex w-44 shrink-0 items-center justify-end gap-2 text-caption text-fg-muted">
                  {s.current ? 'This browser' : `Active ${relativeTime(s.lastSeenAt)}`}
                  <Dot tone={s.current ? 'success' : 'neutral'} />
                </span>
                <span className="flex w-20 shrink-0 justify-end">
                  {!s.current && (
                    <Button size="sm" variant="ghost" loading={end.isPending && end.variables === s.id} onClick={() => end.mutate(s.id)}>
                      Sign Out
                    </Button>
                  )}
                </span>
              </li>
            )
          })}
          {list.length > 5 && <MoreRow hidden={list.length - 5} open={all} onToggle={() => setAll((a) => !a)} />}
        </ul>
      )}
      <ConfirmDialog
        open={confirmOthers}
        onOpenChange={setConfirmOthers}
        title="Sign out everywhere else?"
        description={`${others} other ${others === 1 ? 'session ends' : 'sessions end'}; this browser stays signed in. API tokens keep working.`}
        confirmLabel="Sign Out"
        loading={end.isPending}
        onConfirm={() => end.mutate('others')}
      />
    </Section>
  )
}
