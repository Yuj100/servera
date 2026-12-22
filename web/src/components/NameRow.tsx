import { useMutation } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { Row } from '@/components/Pane'
import { DrawnCheck } from '@/components/ui/DoneButton'
import { Input } from '@/components/ui/Input'
import { Spinner } from '@/components/ui/Spinner'
import { errorMessage } from '@/lib/api'
import { useFlash } from '@/lib/motion'

/**
 * The name saves when the field is left or Enter is pressed, and says so with a check; Escape puts
 * back what it was. What cannot be saved stays in the field with the reason.
 */
export function NameRow({ name: called, maxLength, onSave }: { name: string; maxLength: number; onSave: (name: string) => Promise<unknown> }) {
  const id = useId()
  const [draft, setDraft] = useState<string | null>(null)
  const [empty, setEmpty] = useState(false)
  const [saved, flashSaved] = useFlash(1800)
  const save = useMutation({
    mutationFn: onSave,
    // The row shows a failure itself.
    meta: { silent: true },
    onSuccess: (_r, name) => {
      // Unless something else was typed in the meantime.
      setDraft((d) => (d?.trim() === name ? null : d))
      flashSaved()
    },
  })
  const commit = () => {
    const name = draft?.trim()
    if (name === undefined || (save.isPending && save.variables === name)) return
    if (name === called) return setDraft(null)
    setEmpty(!name)
    if (name) save.mutate(name)
  }
  // Leaving the page is a way of leaving the field too.
  const leave = useRef(() => {})
  useEffect(() => {
    leave.current = commit
  })
  useEffect(() => () => leave.current(), [])
  const problem = empty ? 'It needs a name.' : save.error ? errorMessage(save.error) : undefined
  return (
    <div>
      <Row
        title={<label htmlFor={id}>Name</label>}
        className="py-1.5! max-sm:gap-y-1.5! max-sm:pt-2.5! max-sm:pb-3! max-sm:[&>span:last-child]:w-full"
      >
        <span className="relative block w-full sm:w-80">
          <Input
            id={id}
            value={draft ?? called}
            maxLength={maxLength}
            spellCheck={false}
            autoComplete="off"
            aria-invalid={!!problem || undefined}
            aria-description={problem}
            className="pr-10!"
            onChange={(e) => {
              setDraft(e.target.value)
              setEmpty(false)
              save.reset()
            }}
            onBlur={(e) => {
              // Another window came to the front: the field was not left.
              if (document.activeElement !== e.target) commit()
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commit()
              if (e.key === 'Escape' && draft !== null) {
                e.stopPropagation()
                setDraft(null)
                setEmpty(false)
                save.reset()
              }
            }}
          />
          <span className="pointer-events-none absolute inset-y-0 right-3.5 flex items-center" role="status">
            {save.isPending ? (
              <Spinner className="size-3.5 animate-appear" label="Saving" />
            ) : (
              // Until something else is typed.
              saved &&
              draft === null && (
                <>
                  <DrawnCheck className="text-success" />
                  <span className="sr-only">Saved</span>
                </>
              )
            )}
          </span>
        </span>
      </Row>
      {problem && (
        <p role="alert" className="px-5 pb-3 text-caption break-words text-danger sm:ml-auto sm:w-85 sm:pl-0">
          {problem}
        </p>
      )}
    </div>
  )
}
