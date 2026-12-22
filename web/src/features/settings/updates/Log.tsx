import { useLayoutEffect, useRef } from 'react'
import { Group } from '@/components/Pane'
import { CopyInline } from '@/components/ui/CopyField'
import { Disclosure } from '@/components/ui/Disclosure'

/** What the upgrader wrote, behind one row. */
export function LogGroup({ text }: { text?: string }) {
  if (!text?.trim()) return null
  return (
    <Group>
      <Disclosure title="Log">
        <Log text={text} />
      </Disclosure>
    </Group>
  )
}

/** Its lines, from the end: what went wrong stands there. While it is written, the end stays in view for who reads it. */
export function Log({ text }: { text: string }) {
  const box = useRef<HTMLPreElement>(null)
  const atEnd = useRef(true)
  useLayoutEffect(() => {
    if (atEnd.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [text])
  return (
    <div className="flex flex-col items-start gap-2">
      <pre
        ref={box}
        tabIndex={0}
        aria-label="Log"
        onScroll={(e) => (atEnd.current = e.currentTarget.scrollHeight - e.currentTarget.scrollTop - e.currentTarget.clientHeight < 24)}
        className="max-h-80 w-full overflow-auto rounded-xs font-mono text-caption leading-relaxed break-words whitespace-pre-wrap text-fg-muted"
      >
        {text.trim()}
      </pre>
      <span className="-ml-2.5">
        <CopyInline value={text.trim()} label="Copy the log" />
      </span>
    </div>
  )
}
