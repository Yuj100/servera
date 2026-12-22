import { useNavigate, type LinkProps } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { cn } from '@/lib/cn'
import { useWayBack } from '@/lib/wayBack'
import { IconButton } from './IconButton'

/** Where it stands on a page that fills the window. */
export const atEdge = 'absolute top-[18px] left-3 z-10 sm:left-4'

/**
 * The arrow of what has a way back of its own. There is one arrow on the screen: where the bar has one,
 * as on a phone, that one goes this way and this one is not there (index.css, "own-arrow").
 */
export function BackArrow({ label = 'Back', to, onBack, className }: { label?: string; className?: string } & ({ to: LinkProps; onBack?: undefined } | { to?: undefined; onBack: () => void })) {
  const navigate = useNavigate()
  const go = () => (to ? void navigate(to) : onBack!())
  useWayBack(go)
  return (
    <IconButton label={label} tooltip={false} onClick={go} className={cn('own-arrow', className)}>
      <ChevronLeft className="size-5" />
    </IconButton>
  )
}
