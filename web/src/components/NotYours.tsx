import { EmptyState } from '@/components/ui/EmptyState'

/** A place that the person's role does not open: whose it is, in the same words everywhere. */
export function NotYours({ who }: { who: 'administrators' | 'viewers' }) {
  return <EmptyState className="h-full" title={who === 'administrators' ? 'Only administrators can open this' : 'Viewers cannot open this'} />
}
