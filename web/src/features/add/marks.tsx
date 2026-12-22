import { Archive, Bot, Braces, Clock, Container, Database, FileCode2, GitBranch, LayoutGrid, SquareDashed, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { LanguageMark } from '@/components/LanguageMark'
import { ServiceIcon } from '@/components/ServiceIcon'
import { SourceLogo } from '@/components/SourceLogo'
import { RailwayMark } from '@/components/SourceMarks'
import { StackMark } from '@/components/StackMark'
import { cn } from '@/lib/cn'
import type { GitProvider } from '@/lib/github'
import type { Stack, Template } from '@/lib/types'
import type { Choice } from './choices'

const GLYPHS: Record<Exclude<Choice, 'railway'>, LucideIcon> = {
  git: GitBranch,
  database: Database,
  template: LayoutGrid,
  image: Container,
  function: Braces,
  cron: Clock,
  bucket: Archive,
  compose: FileCode2,
  empty: SquareDashed,
  prompt: Bot,
}

/** A line drawing in the row's mark. */
export function Glyph({ of: Icon, className }: { of: LucideIcon; className?: string }) {
  return <Icon aria-hidden className={cn('size-5 stroke-[1.75] text-fg-muted', className)} />
}
export const ChoiceMark = ({ choice }: { choice: Choice }) => (choice === 'railway' ? <RailwayMark className="size-[18px] text-fg-muted" /> : <Glyph of={GLYPHS[choice]} />)

export const DatabaseMark = ({ database: { key, icon } }: { database: Template }) => <ServiceIcon service={{ template: key, icon, kind: 'database' }} size="sm" className="size-5 [&>img]:size-5" />
export const TemplateMark = ({ template }: { template: Pick<Stack, 'icon'> }) => <StackMark icon={template.icon} className="size-5" />
/** The logo of what an image runs, or Docker's whale. */
export const ImageMark = ({ image }: { image: string }) =>
  /postgres|redis|valkey|mysql|mariadb|mongo|nginx|rabbitmq|adminer/.test(image) ? <ServiceIcon service={{ template: '', icon: '', kind: 'app' }} source={{ type: 'image', image, autoDeploy: false }} size="sm" className="size-5 [&>img]:size-5" /> : <SourceLogo kind="docker" />
/** Where a repository is; a branch for a server nobody knows. */
export const RepoMark = ({ provider = 'github' }: { provider?: GitProvider }) => (provider === 'git' ? <Glyph of={GitBranch} /> : <SourceLogo kind={provider} />)

const LOGOS: Partial<Record<Choice, () => ReactNode>> = {
  git: () => (['github', 'gitlab', 'gitea'] as const).map((kind) => <SourceLogo key={kind} kind={kind} className="size-[18px]!" />),
  database: () => ['postgres', 'mysql', 'redis', 'mongo'].map((key) => <ServiceIcon key={key} service={{ template: key, icon: key, kind: 'database' }} size="xs" className="size-[18px] [&>img]:size-[18px]" />),
  template: () => ['wordpress', 'ghost', 'n8n', 'grafana'].map((icon) => <StackMark key={icon} icon={icon} className="size-[18px]" />),
  image: () => <SourceLogo kind="docker" />,
  function: () => ['bun', 'node', 'python', 'go'].map((runtime) => <LanguageMark key={runtime} runtime={runtime} className="size-[18px]" />),
}

/** What a choice is about, said by the logos of what is behind it. */
export function ChoiceLogos({ choice }: { choice: Choice }) {
  const logos = LOGOS[choice]
  return logos && <span className="flex items-center gap-3 text-fg">{logos()}</span>
}
