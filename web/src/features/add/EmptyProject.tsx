import { Plus } from 'lucide-react'
import { useWindowActions } from '@/app/windowActions'
import { Button } from '@/components/ui/Button'

/** What stands on the map of a project with nothing in it. */
export function EmptyProject(_: { projectId: string; environmentId: string }) {
  const { add } = useWindowActions()
  return (
    <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
      <Button variant="primary" size="lg" className="pointer-events-auto animate-rise" icon={<Plus className="size-[18px]" />} onClick={add}>
        Add Your First Service
      </Button>
    </div>
  )
}
