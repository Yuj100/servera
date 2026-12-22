import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { AuthLayout } from '@/features/auth/AuthLayout'
import { once } from '@/features/auth/once'
import { troubleOf } from '@/features/auth/words'
import { api, isApiError } from '@/lib/api'
import { cn } from '@/lib/cn'
import { keys } from '@/lib/queries'
import { allowLabel, askedLines, outcomeOf, titleOf, type Approval } from './words'

/**
 * What an agent or a script wants to do, what the server knows about it, and the two answers
 * (ADR 0108). It is opened from a terminal, a notification or the list of what needs someone, so it
 * stands outside the app, like the page that signs a terminal in.
 */
export function ApprovePage({ id }: { id: string }) {
  const client = useQueryClient()
  const asked = useQuery({
    queryKey: keys.approval(id),
    queryFn: () => api.approval(id),
    // It can be answered on a phone, run out or be used while this page is open.
    refetchInterval: (q) => (q.state.data?.state === 'waiting' || q.state.data?.canTakeBack ? 3000 : false),
    retry: (n, err) => !(isApiError(err) && err.status === 404) && n < 2,
  })
  const [one] = useState(once)
  const answer = useMutation({
    mutationFn: (allow: boolean) => api.answerApproval(id, allow),
    // The page shows a failure itself.
    meta: { silent: true },
    onSuccess: (a) => {
      client.setQueryData(keys.approval(id), a)
      void client.invalidateQueries({ queryKey: keys.needs })
    },
    // Someone else answered first, its time was over, or it was used: show that.
    onError: () => asked.refetch(),
  })

  const a = asked.data
  if (!a) {
    if (asked.isPending) return <AuthLayout />
    return isApiError(asked.error) && asked.error.status === 404 ? (
      <AuthLayout title="Nothing to Allow" line="There is no such question, or it is not yours to see.">
        <Leave />
      </AuthLayout>
    ) : (
      <AuthLayout title="No Answer" line={troubleOf(asked.error).text}>
        <Button size="lg" className="w-full" loading={asked.isFetching} onClick={() => void asked.refetch()}>
          Try Again
        </Button>
      </AuthLayout>
    )
  }
  if (a.state !== 'waiting') return <Answered question={a} here={answer.isSuccess} trouble={answer.isError ? troubleOf(answer.error).text : ''} takingBack={answer.isPending} onTakeBack={() => void one(() => answer.mutateAsync(false))} />

  return (
    <AuthLayout title={titleOf(a)}>
      {a.facts.length > 0 && (
        <ul className="mb-8 flex flex-col gap-1.5 text-center text-body text-fg-muted">
          {a.facts.map((fact) => (
            <li key={fact} className="text-balance [overflow-wrap:anywhere]">
              {fact}
            </li>
          ))}
        </ul>
      )}
      {a.canAnswer ? (
        <div className="grid grid-cols-2 gap-2.5">
          <Button size="lg" loading={answer.isPending && !answer.variables} disabled={answer.isPending} onClick={() => void one(() => answer.mutateAsync(false))}>
            Don’t Allow
          </Button>
          <Button size="lg" variant="primary" loading={answer.isPending && answer.variables} disabled={answer.isPending} onClick={() => void one(() => answer.mutateAsync(true))}>
            {allowLabel(a)}
          </Button>
        </div>
      ) : (
        <Leave />
      )}
      <p role={answer.isError ? 'alert' : undefined} className={cn('mt-4 text-center text-caption text-balance [overflow-wrap:anywhere]', answer.isError ? 'text-danger' : 'text-fg-muted')}>
        {answer.isError
          ? troubleOf(answer.error).text
          : askedLines(a).map((line) => (
              <span key={line} className="block">
                {line}
              </span>
            ))}
      </p>
    </AuthLayout>
  )
}

/** After the answer: what follows from it, the way back while a yes stands, and the next question when one waits. */
function Answered({ question, here, trouble, takingBack, onTakeBack }: { question: Approval; here: boolean; trouble: string; takingBack: boolean; onTakeBack: () => void }) {
  const waiting = useQuery({ queryKey: keys.approvals, queryFn: api.approvals })
  const next = waiting.data?.find((q) => q.canAnswer && q.id !== question.id)
  return (
    <AuthLayout title={titleOf(question)} line={outcomeOf(question, here)}>
      {question.state === 'allowed' && <DrawnCheck className="mx-auto mb-8 size-10 text-success" />}
      {!waiting.isPending && (
        <div className={cn('grid gap-2.5', question.canTakeBack && 'grid-cols-2')}>
          {question.canTakeBack && (
            <Button size="lg" loading={takingBack} onClick={onTakeBack}>
              Take Back
            </Button>
          )}
          <Leave next={next?.id} />
        </div>
      )}
      {question.canTakeBack && trouble && (
        <p role="alert" className="mt-4 text-center text-caption text-balance text-danger">
          {trouble}
        </p>
      )}
    </AuthLayout>
  )
}

/** The way on: the next question, or into the dashboard. */
function Leave({ next }: { next?: string }) {
  const navigate = useNavigate()
  return (
    <Button size="lg" className="w-full" onClick={() => void navigate(next ? { to: '/approve/$id', params: { id: next } } : { to: '/' })}>
      {next ? 'Next Question' : 'Open Servera'}
    </Button>
  )
}
