import { useMutation } from '@tanstack/react-query'
import { ImagePlus, X } from 'lucide-react'
import { useId, useRef } from 'react'
import { Row } from '@/components/Pane'
import { FieldButton } from '@/components/ui/FieldButton'
import { IconButton } from '@/components/ui/IconButton'
import { Spinner } from '@/components/ui/Spinner'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { squareLogo } from '@/lib/logo'
import { ProjectLogo } from './ProjectLogo'

/** Where a picture goes before there is one. */
export function EmptyLogo({ className }: { className?: string }) {
  return (
    <span
      aria-hidden
      className={cn('flex size-full items-center justify-center rounded-card bg-surface-2 text-fg-subtle transition-colors group-hover:bg-surface-3 group-hover:text-fg-muted', className)}
    >
      <ImagePlus className="size-6" strokeWidth={1.5} />
    </span>
  )
}

/**
 * The row of a picture that stands for something: a field that shows it, and chooses another.
 * Any image is cropped to a square from its centre before it is uploaded.
 */
export function LogoPicker({ logo, upload, remove }: { logo?: string; upload: (png: Blob) => Promise<unknown>; remove: () => Promise<unknown> }) {
  const input = useRef<HTMLInputElement>(null)
  const field = useRef<HTMLButtonElement>(null)
  const id = useId()
  // The row shows a failure itself, both times.
  const put = useMutation({ mutationFn: async (file: File) => upload(await squareLogo(file)), meta: { silent: true } })
  const del = useMutation({ mutationFn: remove, meta: { silent: true } })
  const busy = put.isPending || del.isPending
  const problem = put.error ?? del.error
  const choose = () => {
    put.reset()
    del.reset()
    input.current?.click()
  }
  return (
    <div>
      <Row title={<label htmlFor={id}>Icon</label>} className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full">
        <span className="relative block w-full sm:w-80">
          <FieldButton ref={field} id={id} aria-label={logo ? 'Icon: its own' : 'Icon: none'} noChevron className="pr-11!" disabled={busy} onClick={choose} icon={busy ? <Spinner className="size-4" /> : logo && <ProjectLogo logo={logo} size="xs" />} empty={!logo}>
            {logo ? 'Choose another image' : 'Choose an image'}
          </FieldButton>
          {logo && !busy && (
            <span className="absolute inset-y-1 right-1">
              <IconButton
                label="Remove"
                size="sm"
                onClick={() => {
                  del.mutate()
                  // The button goes with the picture; the keyboard goes on in the field.
                  field.current?.focus()
                }}
              >
                <X className="size-4" />
              </IconButton>
            </span>
          )}
        </span>
      </Row>
      {problem && (
        <p role="alert" className="px-5 pb-3 text-caption break-words text-danger sm:text-right">
          {errorMessage(problem)}
        </p>
      )}
      <input
        ref={input}
        type="file"
        hidden
        accept="image/png,image/jpeg,image/webp,image/gif,image/avif"
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) put.mutate(f)
        }}
      />
    </div>
  )
}
