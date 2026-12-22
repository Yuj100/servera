import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { keys } from './queries'
import { keptFailure } from './useFailure'

it('goes on saying what went wrong while it is asked again, until there is an answer', async () => {
  const answers = [new Error('first'), new Error('second'), 'an answer']
  const asked = new QueryObserver(new QueryClient(), {
    queryKey: keys.me,
    queryFn: async () => {
      const a = answers.shift()!
      if (a instanceof Error) throw a
      return a
    },
    retry: false,
  })
  const query: string[] = []
  const said: string[] = []
  let last: Error | null = null
  const stop = asked.subscribe((r) => {
    query.push(r.status)
    last = keptFailure(last, r)
    said.push(last?.message ?? (r.data ? 'well' : 'waiting'))
  })
  await asked.refetch({ cancelRefetch: false })
  await asked.refetch()
  await asked.refetch()
  stop()
  // Asked again, the query itself forgets that it failed: a page that asks it for its error blinks.
  expect(query.slice(query.indexOf('error'))).toContain('pending')
  expect(said.filter((s, i) => s !== said[i - 1])).toEqual(['waiting', 'first', 'second', 'well'].slice(said[0] === 'waiting' ? 0 : 1))
})
