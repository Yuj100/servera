import { cn } from '@/lib/cn'

const SIZES = {
  xs: 'size-4 rounded',
  sm: 'size-5 rounded-xs',
  md: 'size-6 rounded-xs',
  lg: 'size-8 rounded-control',
  xl: 'size-16 rounded-card',
} as const

/**
 * A project's own logo, left of its name wherever the name appears. Without one there is nothing:
 * the same mark beside every name would say nothing (experience.md, "Projects").
 */
export function ProjectLogo({ logo, size = 'md', className }: { logo?: string; size?: keyof typeof SIZES; className?: string }) {
  if (!logo) return null
  return <img src={logo} alt="" aria-hidden className={cn('shrink-0 object-cover shadow-[0_0_0_1px_var(--border)]', SIZES[size], className)} />
}
