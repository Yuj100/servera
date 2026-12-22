import { Package } from 'lucide-react'
import { GitHubMark, GitProviderMark } from '@/components/GitProviderMark'
import { DockerMark } from '@/components/SourceMarks'
import { cn } from '@/lib/cn'

export type SourceLogoKind = 'github' | 'gitlab' | 'gitea' | 'forgejo' | 'docker' | 'registry'

/**
 * Where code and images come from, by its own logo in its own colours, bare on the page's surface.
 * GitHub's is one colour and takes the text's; a registry nobody knows is a package.
 */
export function SourceLogo({ kind, className }: { kind: SourceLogoKind; className?: string }) {
  const size = cn('size-5 shrink-0', className)
  switch (kind) {
    case 'github':
      return <GitHubMark className={size} />
    case 'gitlab':
      return <GitLabLogo className={size} />
    case 'gitea':
      return <GitProviderMark provider="gitea" className={cn(size, 'text-[#609926]')} />
    case 'forgejo':
      return <ForgejoLogo className={size} />
    case 'docker':
      return <DockerMark className={size} />
    case 'registry':
      return <Package aria-hidden className={cn(size, 'text-fg-muted')} />
  }
}

/** GitLab's logo (gitlab-org/gitlab, app/assets/images/logo.svg, MIT). */
function GitLabLogo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 25 24" aria-hidden className={className}>
      <path
        fill="#e24329"
        d="m24.507 9.5-.034-.09L21.082.562a.896.896 0 0 0-1.694.091l-2.29 7.01H7.825L5.535.653a.898.898 0 0 0-1.694-.09L.451 9.411.416 9.5a6.297 6.297 0 0 0 2.09 7.278l.012.01.03.022 5.16 3.867 2.56 1.935 1.554 1.176a1.051 1.051 0 0 0 1.268 0l1.555-1.176 2.56-1.935 5.197-3.89.014-.01A6.297 6.297 0 0 0 24.507 9.5Z"
      />
      <path fill="#fc6d26" d="m24.507 9.5-.034-.09a11.44 11.44 0 0 0-4.56 2.051l-7.447 5.632 4.742 3.584 5.197-3.89.014-.01A6.297 6.297 0 0 0 24.507 9.5Z" />
      <path fill="#fca326" d="m7.707 20.677 2.56 1.935 1.555 1.176a1.051 1.051 0 0 0 1.268 0l1.555-1.176 2.56-1.935-4.743-3.584-4.755 3.584Z" />
      <path fill="#fc6d26" d="M5.01 11.461a11.43 11.43 0 0 0-4.56-2.05L.416 9.5a6.297 6.297 0 0 0 2.09 7.278l.012.01.03.022 5.16 3.867 4.745-3.584-7.444-5.632Z" />
    </svg>
  )
}

/** Forgejo's logo (Caesar Schinas, CC BY-SA 4.0). */
function ForgejoLogo({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 212 212" aria-hidden className={className} fill="none" strokeWidth="25">
      <g transform="translate(6 6)">
        <path stroke="#f60" d="M58 168V70a50 50 0 0 1 50-50h20" />
        <path stroke="#d40000" d="M58 168v-30a50 50 0 0 1 50-50h20" />
        <g strokeWidth="15">
          <circle stroke="#f60" cx="142" cy="20" r="18" />
          <circle stroke="#d40000" cx="142" cy="88" r="18" />
          <circle stroke="#d40000" cx="58" cy="180" r="18" />
        </g>
      </g>
    </svg>
  )
}
