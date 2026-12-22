import { toast } from 'sonner'

/**
 * What was made opens by itself for the one who waited for it; whoever went on is told, and stays where
 * they are. `trouble` is what went wrong once there was something to open.
 */
export function arrive(waited: boolean, name: string, open: () => Promise<unknown>, trouble?: string): unknown {
  if (waited) {
    if (trouble) toast.error(trouble)
    return open()
  }
  const action = { label: 'Open', onClick: () => void open() }
  if (trouble) toast.error(trouble, { action })
  else toast.success(`${name} created`, { duration: 10_000, action })
}
