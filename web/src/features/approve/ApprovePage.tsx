import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { ErrorState } from '@/components/ui/EmptyState'
import { AuthLayout } from '@/features/auth/AuthLayout'
import { api, errorMessage, isApiError } from '@/lib/api'
import { keys } from '@/lib/queries'
import { allowLabel, askedLine, outcomeOf, titleOf, type Approval } from './words'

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
    // It can be answered on a phone, or run out, while this page is open.
    refetchInterval: (q) => (q.state.data?.state === 'waiting' ? 3000 : false),
    retry: (n, err) => !(isApiError(err) && err.status === 404) && n < 2,
  })
  const answer = useMutation({
    mutationFn: (allow: boolean) => api.answerApproval(id, allow),
    // The page shows a failure itself.
    meta: { silent: true },
    onSuccess: (a) => client.setQueryData(keys.approval(id), a),
    // Someone else answered first, or its time was over: show that.
    onError: () => asked.refetch(),
  })

  const a = asked.data
  if (!a) {
    if (asked.isPending) return <AuthLayout title="">{null}</AuthLayout>
    return isApiError(asked.error) && asked.error.status === 404 ? (
      <AuthLayout title="Not Found">
        <Said>There is no such question, or it is not yours to see.</Said>
      </AuthLayout>
    ) : (
      <AuthLayout title="Servera Did Not Answer">
        <ErrorState message={errorMessage(asked.error)} onRetry={() => void asked.refetch()} />
      </AuthLayout>
    )
  }
  if (a.state !== 'waiting') return <Answered question={a} here={answer.isSuccess} />

  return (
    <AuthLayout title={titleOf(a)}>
      {a.facts.length > 0 && (
        <ul className="-mt-2 mb-8 flex flex-col divide-y divide-border text-body text-fg-muted">
          {a.facts.map((fact) => (
            <li key={fact} className="py-2.5 text-pretty [overflow-wrap:anywhere]">
              {fact}
            </li>
          ))}
        </ul>
      )}
      {a.canAnswer ? (
        <div className="grid grid-cols-2 gap-2.5">
          <Button size="lg" loading={answer.isPending && !answer.variables} disabled={answer.isPending} onClick={() => answer.mutate(false)}>
            Don’t Allow
          </Button>
          <Button size="lg" variant="primary" loading={answer.isPending && answer.variables} disabled={answer.isPending} onClick={() => answer.mutate(true)}>
            {allowLabel(a)}
          </Button>
        </div>
      ) : (
        <Said>You do not have the right to answer this.</Said>
      )}
      {answer.isError && (
        <div className="mt-4">
          <ErrorState message={errorMessage(answer.error)} />
        </div>
      )}
      <p className="mt-4 text-caption text-pretty text-fg-subtle">{askedLine(a)}</p>
    </AuthLayout>
  )
}

/** After the answer: what follows from it, and the next question when one waits. */
function Answered({ question, here }: { question: Approval; here: boolean }) {
  const navigate = useNavigate()
  const waiting = useQuery({ queryKey: keys.approvals, queryFn: api.approvals })
  const next = waiting.data?.find((q) => q.canAnswer && q.id !== question.id)
  return (
    <AuthLayout title={titleOf(question)}>
      {question.state === 'allowed' && <DrawnCheck className="-mt-2 mb-4 size-8 text-success" />}
      <Said>{outcomeOf(question, here)}</Said>
      <Button size="lg" className="mt-8 w-full" onClick={() => void navigate(next ? { to: '/approve/$id', params: { id: next.id } } : { to: '/' })}>
        {next ? 'Next Question' : 'Done'}
      </Button>
    </AuthLayout>
  )
}

function Said({ children }: { children: ReactNode }) {
  return <p className="text-lead text-pretty text-fg-muted [overflow-wrap:anywhere]">{children}</p>
}
