import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { Group, Groups } from '@/components/Pane'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { Unread } from '@/features/settings/Unread'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'
import { useRowsLastTime } from '@/lib/rowsLastTime'
import { useFailure } from '@/lib/useFailure'
import { KeyList } from './KeyList'
import { arrivedSince, nameOf } from './keys'
import { SetUp } from './SetUp'

/** An agent that was handed the prompt is waited for this long. */
const PATIENCE = 20 * 60_000

/**
 * Settings → You → Agents and Tokens: a prompt that sets any agent up, and one list of everything
 * that signs in as you without a browser (an agent is a token with a name).
 */
export function AgentsPage() {
  // The tokens there were when the prompt was copied: the next sign-in is the agent that got it.
  const [before, setBefore] = useState<ReadonlySet<string>>()
  const tokens = useQuery({
    queryKey: keys.tokens,
    queryFn: api.tokens,
    refetchInterval: (q) => (before && !arrivedSince(q.state.data ?? [], before) ? 2500 : false),
  })
  const failure = useFailure(tokens)
  const lastTime = useRowsLastTime('keys', undefined, 3)
  const arrived = before && arrivedSince(tokens.data ?? [], before)

  const patience = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(patience.current), [])
  const wait = () => {
    clearTimeout(patience.current)
    patience.current = setTimeout(() => setBefore(undefined), PATIENCE)
    void tokens.refetch().then(({ data }) => data && setBefore(new Set(data.map((t) => t.id))))
  }

  return (
    <Groups>
      <SetUp waiting={before !== undefined && !arrived} arrived={arrived && nameOf(arrived)} onCopied={wait} />
      {failure ? (
        <Group>
          <Unread title="Agents and tokens" error={failure} busy={tokens.isFetching} onRetry={tokens.refetch} />
        </Group>
      ) : tokens.data ? (
        <KeyList tokens={tokens.data} arrived={arrived?.id} />
      ) : (
        <SkeletonRows rows={lastTime} mark />
      )}
    </Groups>
  )
}
