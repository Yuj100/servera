import { Globe } from 'lucide-react'
import { ServiceIcon } from '@/components/ServiceIcon'
import { cn } from '@/lib/cn'
import type { ReferenceScope, SourceConfig } from '@/lib/types'

/** Whose variable a reference leads to: the service's own mark, or the globe of the shared ones. */
export function ReferenceMark({ service, className }: { service: ReferenceScope | undefined; className?: string }) {
  if (!service) return <Globe aria-hidden className={cn('size-4 shrink-0 text-fg-muted', className)} />
  return (
    <ServiceIcon
      service={{ kind: service.kind as never, template: service.template, icon: service.icon }}
      source={{ type: service.sourceType, repo: service.repo, image: service.image } as SourceConfig}
      size="xs"
      className={className}
    />
  )
}
