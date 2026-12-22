import { useEffect, useRef } from 'react'
import { MarkPicture } from './markPicture'

/** The picture of the entrance (markPicture.ts) behind a page's content, which stands in its middle. It fills its parent. */
export function MarkBackdrop() {
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!host.current) return
    const picture = new MarkPicture(host.current)
    return () => picture.end()
  }, [])
  return <div ref={host} aria-hidden className="pointer-events-none absolute inset-0 overflow-hidden" />
}
