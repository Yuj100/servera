import * as DM from '@radix-ui/react-dropdown-menu'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { BookOpen, Building2, Keyboard, LogOut, Monitor, Moon, Sun, UserRound } from 'lucide-react'
import type { KeyboardEvent } from 'react'
import { MenuContent, MenuItem, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { MenuCheck, MenuLink } from '@/components/ui/MenuLink'
import { segment, segmentRow, Thumb } from '@/components/ui/Tabs'
import { useMarker } from '@/components/ui/useMarker'
import { cn } from '@/lib/cn'
import { GUIDES } from '@/lib/guides'
import { meQuery } from '@/lib/queries'
import { useTheme, type ThemePreference } from '@/lib/theme'
import { setCurrentWorkspace, useWorkspace } from '@/lib/workspace'
import { useSignOut } from './useSignOut'
import { useWindowActions } from './windowActions'

/** Who is signed in, and what is theirs in every window. */
export function AccountMenu({ projectId }: { projectId?: string }) {
  const { shortcuts } = useWindowActions()
  const user = useQuery(meQuery).data?.user
  const { current, workspaces } = useWorkspace()
  const navigate = useNavigate()
  const signOut = useSignOut()
  const name = user?.name || user?.email || 'Account'
  const initials = name
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase())
    .join('')
  return (
    <MenuRoot>
      <MenuTrigger aria-label="Account" title={name} className="flex size-9 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-surface-2 data-[state=open]:bg-surface-2">
        {user?.avatar ? (
          <img src={user.avatar} alt="" draggable={false} className="size-7 rounded-full bg-surface-3 object-cover" />
        ) : (
          <span className="flex size-7 items-center justify-center rounded-full bg-fg text-micro font-semibold text-bg">{initials}</span>
        )}
      </MenuTrigger>
      <MenuContent className="w-60">
        <MenuLink icon={<UserRound />} href="/settings/you">
          <span className="truncate">{name}</span>
        </MenuLink>
        <MenuSeparator />
        {/* Outside a project the path names the workspace, and is the menu of the others. */}
        {projectId && workspaces.length > 1 && (
          <>
            {workspaces.map((w) => (
              <MenuItem
                key={w.id}
                icon={w.logo ? <img src={w.logo} alt="" className="size-4 rounded object-cover" /> : <Building2 />}
                onSelect={() => {
                  setCurrentWorkspace(w.id)
                  void navigate({ to: '/' })
                }}
              >
                <span className="truncate">{w.name}</span>
                {w.id === current?.id && <MenuCheck />}
              </MenuItem>
            ))}
            <MenuSeparator />
          </>
        )}
        <Appearance />
        <div className="max-md:hidden">
          <MenuItem icon={<Keyboard />} onSelect={shortcuts}>
            Keyboard Shortcuts
          </MenuItem>
        </div>
        <MenuLink icon={<BookOpen />} href={GUIDES} newTab>
          Guides
        </MenuLink>
        <MenuSeparator />
        <MenuItem icon={<LogOut />} onSelect={signOut}>
          Sign Out
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}

const THEMES = [
  { theme: 'light', name: 'Light', icon: <Sun /> },
  { theme: 'dark', name: 'Dark', icon: <Moon /> },
  { theme: 'system', name: 'Automatic', icon: <Monitor /> },
] as const

/** Light, dark, or as the device has it: the menu stays open, so that all three can be seen. */
function Appearance() {
  const { preference, setPreference } = useTheme()
  const row = useMarker<HTMLDivElement>()
  const steer = (e: KeyboardEvent<HTMLElement>) => {
    const next = e.key === 'ArrowRight' ? 'nextElementSibling' : e.key === 'ArrowLeft' ? 'previousElementSibling' : undefined
    const to = next && (e.target as HTMLElement)[next]
    if (to instanceof HTMLElement && to.role === 'menuitemradio') to.focus()
  }
  return (
    <DM.RadioGroup
      ref={row}
      aria-label="Appearance"
      value={preference}
      onValueChange={(t) => setPreference(t as ThemePreference)}
      onKeyDown={steer}
      className={cn(segmentRow, 'mb-1 flex w-full')}
    >
      <Thumb />
      {THEMES.map(({ theme, name, icon }) => (
        <DM.RadioItem
          key={theme}
          value={theme}
          aria-label={name}
          title={name}
          onSelect={(e) => e.preventDefault()}
          className={cn(segment, 'flex-1 outline-none focus-visible:shadow-[inset_0_0_0_2px_var(--ring)] data-[state=checked]:text-fg')}
        >
          {icon}
        </DM.RadioItem>
      ))}
    </DM.RadioGroup>
  )
}
