import { useNavigate } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/Button'

/** An empty installation, or an empty workspace of someone with projects elsewhere: one way in. */
export function FirstApp({ workspace }: { workspace?: string }) {
  const navigate = useNavigate()
  return (
    <div className="flex min-h-[60vh] flex-col items-center justify-center text-center animate-rise">
      <h2 className="text-display leading-tight font-semibold tracking-[-0.025em] text-balance max-sm:text-heading">{workspace ? `Nothing in ${workspace} yet` : 'Put your first app online'}</h2>
      <Button variant="primary" size="lg" icon={<Plus className="size-[18px]" />} className="mt-8" onClick={() => void navigate({ to: '/new' })}>
        New Project
      </Button>
    </div>
  )
}
