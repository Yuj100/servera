import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Check, Keyboard, LogOut, Monitor, Moon, Sun, UserRound } from 'lucide-react'
import { MenuContent, MenuItem, MenuLabel, MenuRoot, MenuSeparator, MenuTrigger } from '@/components/ui/Menu'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { meQuery } from '@/lib/queries'
import { forgetSignInProvider } from '@/lib/signIn'
import { useTheme, type ThemePreference } from '@/lib/theme'
import { useWindowActions } from './windowActions'

const themeIcons: Record<ThemePreference, typeof Sun> = { dark: Moon, light: Sun, system: Monitor }
const themeNames: Record<ThemePreference, string> = { light: 'Light', dark: 'Dark', system: 'Automatic' }

/** Who is signed in: the look of the window, the shortcuts, signing out. */
export function AccountMenu({ side = 'right', className }: { side?: 'right' | 'bottom'; className?: string }) {
  const { shortcuts } = useWindowActions()
  const { data } = useQuery(meQuery)
  const { preference, setPreference } = useTheme()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const name = data?.user.name || data?.user.email || 'Account'
  const initials = (data?.user.name || data?.user.email || '?')
    .split(/[\s@.]+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase())
    .join('')
  return (
    <MenuRoot>
      <MenuTrigger
        aria-label="Account and appearance"
        title={name}
        className={cn('flex size-9 shrink-0 items-center justify-center rounded-full transition-colors hover:bg-surface-2', className)}
      >
        {data?.user.avatar ? (
          <img src={data.user.avatar} alt="" draggable={false} className="size-7 shrink-0 rounded-full bg-surface-3 object-cover" />
        ) : (
          <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-fg text-micro font-semibold text-bg">
            {initials}
          </span>
        )}
      </MenuTrigger>
      <MenuContent side={side} className="min-w-56">
        <MenuItem icon={<UserRound />} onSelect={() => void navigate({ to: '/settings/$pane', params: { pane: 'you' } })}>
          {name}
        </MenuItem>
        <MenuSeparator />
        <MenuLabel>Appearance</MenuLabel>
        {(['light', 'dark', 'system'] as const).map((t) => {
          const I = themeIcons[t]
          return (
            <MenuItem key={t} icon={<I />} onSelect={() => setPreference(t)}>
              <span className="flex-1">{themeNames[t]}</span>
              {preference === t && <Check className="size-3.5" />}
            </MenuItem>
          )
        })}
        <MenuSeparator />
        <MenuItem icon={<Keyboard />} onSelect={shortcuts}>
          Keyboard Shortcuts
        </MenuItem>
        <MenuItem
          icon={<LogOut />}
          onSelect={() => {
            forgetSignInProvider()
            void api.logout().finally(() => {
              qc.clear()
              void navigate({ to: '/login', search: { redirect: undefined } })
            })
          }}
        >
          Sign Out
        </MenuItem>
      </MenuContent>
    </MenuRoot>
  )
}
