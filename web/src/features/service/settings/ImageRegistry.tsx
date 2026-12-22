import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { LockKeyhole } from 'lucide-react'
import { registriesQuery } from '@/lib/queries'
import { credentialFor } from '@/lib/registries'
import { useWorkspace } from '@/lib/workspace'

/**
 * Under an image source: the registry credentials it is pulled with, when the workspace has some for
 * it (ADR 0050). A public image says nothing; a private one without credentials says so where its
 * pull fails, in the deployment.
 */
export function ImageRegistry({ image }: { image: string }) {
  const { current: workspace } = useWorkspace()
  const canSee = !!workspace && workspace.role !== 'viewer'
  const data = useQuery({
    ...registriesQuery(workspace?.id ?? ''),
    enabled: canSee && !!image,
    staleTime: 60_000,
  })
  const cred = data.data && credentialFor(data.data.registries, image)
  if (!cred) return null
  return (
    <p className="mt-2 flex min-w-0 items-center gap-1.5 px-1 text-caption text-fg-muted">
      <LockKeyhole className="size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0 truncate">
        Pulled as {cred.username} with the credentials for <span className="font-mono text-fg">{cred.registry}</span>
      </span>
      <span aria-hidden className="shrink-0">
        ·
      </span>
      <Link to="/settings/$pane" params={{ pane: 'sources' }} className="shrink-0 text-fg underline decoration-border-strong underline-offset-2 hover:decoration-fg">
        Registries
      </Link>
    </p>
  )
}
