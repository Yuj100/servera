import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { EmptyLogo } from '@/components/LogoPicker'
import { Initials } from '@/components/Pane'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Form } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Field, Input } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { squareLogo } from '@/lib/logo'

interface Props {
  title: string
  name: string
  picture?: string
  /** A person is a circle, and has initials without a picture. */
  person?: boolean
  maxLength: number
  /** What changed: a name, a new picture, or none (null). */
  save: (change: { name?: string; picture?: Blob | null }) => Promise<unknown>
}

/** The name and the picture of a person or a workspace. Nothing changes before Save. */
export function NamePictureDialog({ open, onOpenChange, ...form }: Props & { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={form.title}>
        <NamePictureForm {...form} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </DialogRoot>
  )
}

function NamePictureForm({ name: savedName, picture: savedPicture, person, maxLength, save, onClose }: Props & { onClose: () => void }) {
  const [name, setName] = useState(savedName)
  // undefined: as it is; null: taken away.
  const [picked, setPicked] = useState<{ blob: Blob; url: string } | null>()
  useEffect(() => () => void (picked && URL.revokeObjectURL(picked.url)), [picked])
  const file = useRef<HTMLInputElement>(null)
  const read = useMutation({
    mutationFn: (f: File) => squareLogo(f, person ? 'image/jpeg' : 'image/png'),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: (blob) => setPicked({ blob, url: URL.createObjectURL(blob) }),
  })
  const put = useMutation({
    mutationFn: () => save({ ...(name.trim() !== savedName && { name: name.trim() }), ...(picked !== undefined && { picture: picked?.blob ?? null }) }),
    // The form shows a failure itself.
    meta: { silent: true },
    onSuccess: onClose,
  })
  const src = picked === undefined ? savedPicture : picked?.url
  const same = name.trim() === savedName && (picked === undefined || (picked === null && !savedPicture))
  const choose = () => file.current?.click()
  return (
    <Form
      className="flex flex-col gap-5"
      onChange={() => put.isError && put.reset()}
      onSend={() => {
        if (same) onClose()
        else put.mutate()
      }}
    >
      <div className="flex items-center gap-5">
        <button type="button" tabIndex={-1} aria-hidden onClick={choose} className={cn('group size-20 shrink-0 overflow-hidden', person ? 'rounded-full' : 'rounded-card')}>
          {person ? (
            <Initials name={name || savedName} src={src} className="size-20 text-heading" />
          ) : src ? (
            <img src={src} alt="" className="size-full object-cover" />
          ) : (
            <EmptyLogo />
          )}
        </button>
        <div className="flex min-w-0 flex-wrap gap-2">
          <Button size="sm" loading={read.isPending} onClick={choose}>
            {src ? 'Change Picture…' : 'Choose Picture…'}
          </Button>
          {src && (
            <Button size="sm" variant="ghost" onClick={() => setPicked(savedPicture ? null : undefined)}>
              Remove
            </Button>
          )}
          {read.error && (
            <p role="alert" className="basis-full text-caption text-danger">
              {errorMessage(read.error)}
            </p>
          )}
        </div>
      </div>
      <Field label="Name" htmlFor="picture-name" wants={!name.trim() && 'Enter a name'}>
        <Input id="picture-name" maxLength={maxLength} autoComplete={person ? 'name' : 'off'} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <input
        ref={file}
        type="file"
        hidden
        accept={`image/png,image/jpeg,image/webp,image/gif,image/avif${person ? ',image/heic' : ''}`}
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) read.mutate(f)
        }}
      />
      <FormError error={put.error} />
      <DialogFooter>
        <DialogCancel onClick={onClose} />
        <Button type="submit" variant="primary" loading={put.isPending}>
          Save
        </Button>
      </DialogFooter>
    </Form>
  )
}
