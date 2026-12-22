import { cn } from '@/lib/cn'

/** What did not work, said where it was tried. */
export function Problems({ says, className }: { says: string[]; className?: string }) {
  if (says.length === 0) return null
  return (
    <div role="alert" className={cn('flex flex-col gap-1.5 text-body text-danger wrap-anywhere', className)}>
      {says.map((s) => (
        <p key={s}>{s}</p>
      ))}
    </div>
  )
}
