import { KeyRound, ShieldCheck } from 'lucide-react'
import { GitHubMark } from '@/components/GitProviderMark'
import { cn } from '@/lib/cn'
import type { Preset } from './providers'

// One-colour marks: Google's and Keycloak's from Simple Icons (CC0-1.0), Microsoft's squares and Okta's ring drawn.
const PATHS: Partial<Record<Preset, string>> = {
  google:
    'M12.48 10.92v3.28h7.84c-.24 1.84-.853 3.187-1.787 4.133-1.147 1.147-2.933 2.4-6.053 2.4-4.827 0-8.6-3.893-8.6-8.72s3.773-8.72 8.6-8.72c2.6 0 4.507 1.027 5.907 2.347l2.307-2.307C18.747 1.44 16.133 0 12.48 0 5.867 0 .307 5.387.307 12s5.56 12 12.173 12c3.573 0 6.267-1.173 8.373-3.36 2.16-2.16 2.84-5.213 2.84-7.667 0-.76-.053-1.467-.173-2.053H12.48z',
  microsoft: 'M1 1h10.4v10.4H1zM12.6 1H23v10.4H12.6zM1 12.6h10.4V23H1zM12.6 12.6H23V23H12.6z',
  okta: 'M12 1a11 11 0 1 0 0 22 11 11 0 0 0 0-22zm0 16.5a5.5 5.5 0 1 1 0-11 5.5 5.5 0 0 1 0 11z',
  keycloak:
    'm18.742 1.182-12.493.002C4.155 4.784 2.079 8.393 0 12.002c2.071 3.612 4.162 7.214 6.252 10.816l12.49-.004 3.089-5.404h2.158v-.002H24L23.996 6.59h-2.168zM8.327 4.792h2.081l1.04 1.8-3.12 5.413 3.117 5.403-1.035 1.81H8.327a2047.566 2047.566 0 0 1-4.168-7.204C5.547 9.606 6.937 7.2 8.327 4.792Zm6.241 0 2.086.003c1.393 2.405 2.78 4.813 4.166 7.222l-4.167 7.2h-2.08c-.382-.562-1.038-1.808-1.038-1.808l3.123-5.405-3.124-5.413z',
}

/** A provider's mark in the text's colour; a key or a shield for one Servera does not know by name. */
export function ProviderMark({ preset, className }: { preset: Preset; className?: string }) {
  if (preset === 'github') return <GitHubMark className={className} />
  const path = PATHS[preset]
  if (!path) return preset === 'saml' ? <ShieldCheck aria-hidden className={cn('text-fg-muted', className)} /> : <KeyRound aria-hidden className={cn('text-fg-muted', className)} />
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden className={className}>
      <path d={path} fillRule="evenodd" />
    </svg>
  )
}
