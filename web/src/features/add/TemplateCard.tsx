import { StackMark } from '@/components/StackMark'
import type { Stack } from '@/lib/types'

/** The template in view: what it is for, its licence and where it comes from. */
export function TemplateCard({ template: { icon, name, description, license, website } }: { template: Stack }) {
  return (
    <div className="px-5 pt-3 pb-6">
      <StackMark icon={icon} className="size-14" />
      <h3 className="mt-5 text-title font-semibold tracking-[-0.015em]">{name}</h3>
      <p className="mt-1.5 text-body leading-relaxed text-fg-muted">{description}</p>
      <p className="mt-4 text-caption leading-relaxed text-fg-subtle">
        {license}
        <br />
        <a href={website} target="_blank" rel="noreferrer" tabIndex={-1} className="transition-colors hover:text-fg">
          {website.replace(/^https?:\/\/(?:www\.)?|\/$/g, '')}
        </a>
      </p>
    </div>
  )
}
