import { cn } from '@/lib/cn'
import { Add } from './Add'
import { useMayAdd } from './useMayAdd'

/** An empty installation, or an empty workspace of someone with projects elsewhere. */
export function FirstApp({ workspace }: { workspace?: string }) {
  const mayAdd = useMayAdd()
  return (
    <div className={cn('mx-auto max-w-[640px] animate-rise', !mayAdd && 'pt-[24vh]')}>
      <h2 className="mb-8 text-center text-display leading-tight font-semibold tracking-[-0.025em] text-balance max-sm:text-heading">{workspace ? `Nothing in ${workspace} yet` : mayAdd ? 'Put your first app online' : 'No projects yet'}</h2>
      {mayAdd && <Add page className="pane rounded-dialog" />}
    </div>
  )
}
