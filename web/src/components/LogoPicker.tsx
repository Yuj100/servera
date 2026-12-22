import { useMutation } from '@tanstack/react-query'
import { ImagePlus, Trash2 } from 'lucide-react'
import { useRef } from 'react'
import { Row } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { MenuItem } from '@/components/ui/Menu'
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
 * The row of a picture: a button to choose one, or the one it has, with another and none behind ⋯.
 * Any image is cropped to a square from its centre before it is uploaded.
 */
export function LogoPicker({
  logo,
  label,
  upload,
  remove,
}: {
  logo?: string
  /** Whose it is, read out. */
  label: string
  upload: (png: Blob) => Promise<unknown>
  remove: () => Promise<unknown>
}) {
  const input = useRef<HTMLInputElement>(null)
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
      <Row
        title="Picture"
        menuLabel={`More for the picture of ${label}`}
        menu={
          logo && (
            <>
              <MenuItem icon={<ImagePlus />} onSelect={choose}>
                Change…
              </MenuItem>
              <MenuItem danger icon={<Trash2 />} onSelect={() => del.mutate()}>
                Remove
              </MenuItem>
            </>
          )
        }
      >
        {logo ? (
          <button type="button" aria-label={`Change the picture of ${label}`} disabled={busy} onClick={choose} className="relative flex rounded-control">
            <ProjectLogo logo={logo} size="lg" className={cn('transition-opacity', busy && 'opacity-40')} />
            {busy && <Spinner className="absolute inset-0 m-auto size-4" />}
          </button>
        ) : (
          // After Remove, whose menu went with the picture, the keyboard goes on here.
          <Button size="sm" loading={put.isPending} onClick={choose} autoFocus={!del.isIdle}>
            Choose…
          </Button>
        )}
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
