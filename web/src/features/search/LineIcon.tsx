import {
  ArrowDownToLine,
  Blocks,
  BookOpen,
  Braces,
  Building2,
  ChartNoAxesColumn,
  Code,
  DatabaseBackup,
  FileDiff,
  FolderKanban,
  Gauge,
  GitPullRequest,
  HardDrive,
  History,
  Keyboard,
  Layers,
  LayoutDashboard,
  LogOut,
  Maximize,
  Monitor,
  Moon,
  Network,
  Plus,
  RotateCw,
  ScrollText,
  Server,
  Settings,
  Sun,
  Table2,
  Trash2,
  type LucideIcon,
} from 'lucide-react'
import { DeployIcon, LeaveIcon } from '@/components/ui/acts'
import { ServiceIcon } from '@/components/ServiceIcon'
import { cn } from '@/lib/cn'
import type { Glyph, Icon } from './lines'

const glyphs: Record<Glyph, LucideIcon> = {
  project: FolderKanban,
  environment: Layers,
  preview: GitPullRequest,
  volume: HardDrive,
  server: Server,
  extension: Blocks,
  workspace: Building2,
  map: Network,
  health: ChartNoAxesColumn,
  overview: Gauge,
  code: Code,
  data: Table2,
  deployments: History,
  backups: DatabaseBackup,
  logs: ScrollText,
  variables: Braces,
  settings: Settings,
  web: LeaveIcon,
  deploy: DeployIcon,
  review: FileDiff,
  add: Plus,
  arrange: LayoutDashboard,
  fit: Maximize,
  'new-environment': Plus,
  sync: ArrowDownToLine,
  'new-workspace': Plus,
  light: Sun,
  dark: Moon,
  system: Monitor,
  shortcuts: Keyboard,
  guides: BookOpen,
  deleted: Trash2,
  'sign-out': LogOut,
  again: RotateCw,
}

/** Everything a line can be, in one column: a mark in its own colours, or a glyph in grey. */
export function LineIcon({ icon, danger }: { icon: Icon; danger?: boolean }) {
  if ('service' in icon) return <ServiceIcon service={icon.service} source={icon.source} size="sm" className="[&>svg]:text-fg-muted" />
  if ('logo' in icon) {
    return (
      <span className="flex size-6 shrink-0 items-center justify-center">
        <img src={icon.logo} alt="" className="size-5 rounded-xs object-cover shadow-[0_0_0_1px_var(--border)]" />
      </span>
    )
  }
  const Glyph = 'glyph' in icon ? glyphs[icon.glyph] : undefined
  return (
    <span aria-hidden className={cn('flex size-6 shrink-0 items-center justify-center [&>svg]:size-[18px]', danger ? 'text-danger' : 'text-fg-muted')}>
      {Glyph ? <Glyph /> : 'drawn' in icon && icon.drawn}
    </span>
  )
}
