import { lazy, Suspense } from 'react'
import { cn } from '@/lib/cn'
import { useMayAdd } from './useMayAdd'

// Most people who come to their projects have some, and never see this.
const Add = lazy(() => import('./Add').then((m) => ({ default: m.Add })))

/** An empty installation, or an empty workspace of someone with projects elsewhere. */
export function FirstApp({ workspace }: { workspace?: string }) {
  const mayAdd = useMayAdd()
  return (
    <div className={cn('mx-auto max-w-[640px] animate-rise', !mayAdd && 'pt-[24vh]')}>
      <h2 className="mb-8 text-center text-display leading-tight font-semibold tracking-[-0.025em] text-balance max-sm:text-heading">{workspace ? `Nothing in ${workspace} yet` : mayAdd ? 'Put your first app online' : 'No projects yet'}</h2>
      {mayAdd && (
        <Suspense fallback={<div className="pane h-[556px] rounded-dialog" />}>
          <Add page className="pane rounded-dialog" />
        </Suspense>
      )}
    </div>
  )
}
