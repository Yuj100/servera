import { useMemo, useState } from 'react'
import { ActionRow, Group } from '@/components/Pane'
import { Disclosure } from '@/components/ui/Disclosure'
import { Markdown } from '@/components/ui/Markdown'
import { cn } from '@/lib/cn'
import { newsOf, type NewsItem } from '@/lib/releaseNotes'
import type { Release } from '@/lib/types'

/** As many entries as are read at a glance; the rest are asked for. */
const MANY = 6

/** What these releases bring, on the page: first what has to be done or known, then one line for each new thing. */
export function News({ releases, before = true }: { releases: Release[]; before?: boolean }) {
  const news = useMemo(() => newsOf(releases), [releases])
  const [all, setAll] = useState(false)
  const items = all || news.items.length <= MANY + 2 ? news.items : news.items.slice(0, MANY)
  return (
    <>
      {before && news.before.length > 0 && (
        <Group title="Before you upgrade">
          {news.before.map((text) => (
            <div key={text} className="px-5 py-4">
              <Markdown text={text} />
            </div>
          ))}
        </Group>
      )}
      {(items.length > 0 || news.text) && (
        <Group title="What’s new">
          {items.map((n) => (
            <Entry key={n.title} n={n} inset="px-5" />
          ))}
          {items.length < news.items.length && <ActionRow onPress={() => setAll(true)}>Show {news.items.length - items.length} More</ActionRow>}
          {news.text && (
            <div className="px-5 py-4">
              <Markdown text={news.text} />
            </div>
          )}
        </Group>
      )}
    </>
  )
}

/** The same in a dialog, all of it. */
export function NewsList({ releases }: { releases: Release[] }) {
  const news = useMemo(() => newsOf(releases), [releases])
  if (news.items.length === 0) return news.text ? <Markdown text={news.text} /> : <p className="text-body text-fg-muted">Its release has no notes.</p>
  return (
    <div className="-my-3 flex flex-col divide-y divide-border">
      {news.items.map((n) => (
        <Entry key={n.title} n={n} inset="" />
      ))}
    </div>
  )
}

/** One new thing in a line, and the rest of what its notes say when it is pressed. */
function Entry({ n, inset }: { n: NewsItem; inset: string }) {
  const kind = n.security ? 'Security' : undefined
  if (n.text) {
    return (
      <Disclosure title={n.title} value={kind} inset={inset}>
        <Markdown text={n.text} />
      </Disclosure>
    )
  }
  return (
    <div className={cn('flex min-h-[52px] items-center gap-4 py-3 text-body', inset)}>
      <span className="min-w-0 flex-1 font-medium text-pretty break-words">{n.title}</span>
      {kind && <span className="shrink-0 text-fg-muted">{kind}</span>}
    </div>
  )
}
