import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Choice } from '@/components/ui/Choice'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { OtpInput } from '@/components/ui/OtpInput'
import { api, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { relativeTime } from '@/lib/format'
import { keys, meQuery } from '@/lib/queries'
import { AuthLayout, EmailAddress, QuietButton } from './AuthLayout'
import { once } from './once'
import { terminalCode, troubleOf, whoAsks, type Trouble } from './words'

/**
 * Confirms a `servera login` device code and issues an API token to that terminal, a person's or an
 * agent's. The code is always typed by the person from their own terminal, never taken from the link:
 * otherwise anyone could send a link with their own code and get their CLI approved by whoever clicks it.
 */
export function CliLoginPage() {
  const [typed, setTyped] = useState('')
  const code = typed.length === 8 ? terminalCode(typed) : ''
  const me = useQuery(meQuery)
  const info = useQuery({ queryKey: keys.cliLogin(code), queryFn: () => api.cliLoginInfo(code), enabled: code !== '', retry: false, refetchOnWindowFocus: false })
  const [one] = useState(once)
  /** What it is for, once chosen: before that, an agent is for its project and a person for everything. */
  const [picked, setPicked] = useState<'project' | 'everything'>()
  const decide = useMutation({
    mutationFn: (allow: boolean) => api.cliLoginApprove({ userCode: code, approve: allow, projectId: allow && only ? info.data?.project?.id : undefined }),
    // The page shows a failure itself.
    meta: { silent: true },
    onError: (err) => {
      // It ran out while they were reading: a new one is asked for.
      if (isApiError(err) && err.status === 404) setTyped('')
    },
  })

  const project = info.data?.project
  const only = !!project && (picked ?? (info.data?.agent ? 'project' : 'everything')) === 'project'

  if (decide.isSuccess || info.data?.approved) {
    return decide.variables === false ? (
      <AuthLayout title="Not Allowed" line="You can close this tab." />
    ) : (
      <AuthLayout title="Terminal Signed In" line="You can close this tab.">
        <DrawnCheck className="mx-auto size-10 text-success" />
      </AuthLayout>
    )
  }
  if (!info.data) {
    const trouble: Trouble | undefined = info.error ? troubleOf(info.error) : decide.error ? { field: 'code', text: 'This code has expired. Enter a new one.' } : undefined
    const wrong = trouble?.field === 'code'
    return (
      <AuthLayout title="Sign In a Terminal" line="Enter the code it shows.">
        <OtpInput
          id="door-code"
          letters
          length={8}
          autoFocus
          value={typed}
          busy={info.isFetching}
          invalid={wrong}
          describedBy="door-code-error"
          onChange={(v) => {
            setTyped(v)
            decide.reset()
          }}
        />
        <p id="door-code-error" role="alert" className="mt-3 min-h-5 text-center text-caption text-balance text-danger">
          {trouble?.text}
        </p>
        {trouble && !wrong && (
          <div className="mt-2 flex justify-center">
            <QuietButton onClick={() => void info.refetch()}>Try Again</QuietButton>
          </div>
        )}
      </AuthLayout>
    )
  }

  const { ip, requestedFromHere, createdAt } = info.data
  const facts = [
    ['Code', <span className="font-mono tracking-wider">{code}</span>],
    ['Address', ip ? `${ip}, ${requestedFromHere ? 'this' : 'another'} network` : 'Not known'],
    ['Requested', relativeTime(createdAt)],
  ] as const
  return (
    <AuthLayout
      title="Allow This Terminal?"
      line={
        <>
          <span className="text-fg">{whoAsks(info.data)}</span> asks to {project ? 'sign in as' : 'do everything'}{' '}
          {me.data ? <EmailAddress>{me.data.user.email}</EmailAddress> : 'you'}
          {project ? '.' : ' can.'}
        </>
      }
    >
      {project && (
        <div role="radiogroup" aria-label="What is it for?" className="mb-6 grid gap-2.5">
          <Choice on={only} onSelect={() => setPicked('project')} title="My agent, on this project" text={`Only ${project.name}, for 30 days`} />
          <Choice on={!only} onSelect={() => setPicked('everything')} title="Me, everywhere" text="Everything you can do" />
        </div>
      )}
      <dl className="flex flex-col gap-2.5 text-body">
        {facts.map(([name, value]) => (
          <div key={name} className="flex justify-between gap-6">
            <dt className="text-fg-muted">{name}</dt>
            <dd className="min-w-0 text-right text-pretty [overflow-wrap:anywhere]">{value}</dd>
          </div>
        ))}
      </dl>
      <div className="mt-8 grid grid-cols-2 gap-2.5">
        <Button size="lg" disabled={decide.isPending} onClick={() => void one(() => decide.mutateAsync(false))}>
          Don’t Allow
        </Button>
        <Button variant="primary" size="lg" loading={decide.isPending && decide.variables} disabled={decide.isPending} onClick={() => void one(() => decide.mutateAsync(true))}>
          Allow
        </Button>
      </div>
      <p role={decide.isError ? 'alert' : undefined} className={cn('mt-4 text-center text-caption text-balance', decide.isError ? 'text-danger' : 'text-fg-muted')}>
        {decide.isError ? troubleOf(decide.error).text : 'Did someone send you this code? Do not allow it.'}
      </p>
    </AuthLayout>
  )
}
