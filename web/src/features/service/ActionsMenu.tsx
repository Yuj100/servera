import { Ellipsis } from 'lucide-react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import type { ServiceAction } from './serviceActions'

/** What else can be done to a service, behind the ⋯ at the end of its Overview's first line. */
export function ActionsMenu({ actions }: { actions: ServiceAction[] }) {
  if (actions.length === 0) return null
  return (
    <MenuRoot>
      <MenuTrigger asChild>
        <IconButton label="More" tooltip={false} className="bg-surface-2 hover:bg-surface-3">
          <Ellipsis className="size-[18px]" />
        </IconButton>
      </MenuTrigger>
      <MenuContent>
        {actions.map((a, i, all) => (
          <span key={a.id}>
            {a.danger && i > 0 && !all[i - 1].danger && <MenuSeparator />}
            <MenuItem icon={a.icon} danger={a.danger} disabled={a.pending} onSelect={a.run}>
              {a.label}
            </MenuItem>
          </span>
        ))}
      </MenuContent>
    </MenuRoot>
  )
}
