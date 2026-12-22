import type { RouterHistory } from '@tanstack/react-router'
import { toast } from 'sonner'

/** Takes note of the page that is open, and tells later whether it was never left, not even to come back. */
export function staying({ location: { href }, subscribe }: RouterHistory): () => boolean {
  let left = false
  const end = subscribe(({ location }) => {
    if (location.href === href) return
    left = true
    end()
  })
  return () => !left
}

/**
 * What was made opens by itself for the one who waited for it; whoever went on is told, and stays where
 * they are. `trouble` is what went wrong once there was something to open, `did` what was done with it.
 */
export function arrive(waited: boolean, name: string, open: () => Promise<unknown>, trouble?: string, did = 'created'): unknown {
  if (waited) {
    if (trouble) toast.error(trouble)
    return open()
  }
  const action = { label: 'Open', onClick: () => void open() }
  if (trouble) toast.error(trouble, { action })
  else toast.success(`${name} ${did}`, { duration: 10_000, action })
}
