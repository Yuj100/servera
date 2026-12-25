import * as RD from '@radix-ui/react-dialog'
import { TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { giveFocusBack } from '@/lib/focus'
import { Button } from './Button'
import { overlayClass, sheetClass } from './Dialog'
import { DialogOverlay } from './DialogOverlay'
import { Field, Input } from './Input'
import { Form } from './Form'

/**
 * A question before something important: what will happen, then Cancel and the action, the
 * action on the right in its colour. With `confirmText`, the name must be typed first. No symbol
 * over the title: the action's colour says it is destructive, and `warning` puts a small warning
 * sign beside the title only when something has gone wrong.
 */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  warning,
  children,
  confirmLabel,
  confirmText,
  danger,
  loading,
  under,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  description?: ReactNode
  /** Something went wrong and the question is about going on anyway. */
  warning?: boolean
  children?: ReactNode
  confirmLabel: string
  confirmText?: string
  danger?: boolean
  loading?: boolean
  /** Another way to do the same, in quiet words under the buttons. */
  under?: ReactNode
  onConfirm: () => void
}) {
  const [typed, setTyped] = useState('')
  const before = useRef<HTMLElement | null>(null)
  // It may become another question in its place, such as "without a backup?". That one is read anew, and
  // the second half of a double click does not answer it.
  const content = useRef<HTMLDivElement>(null)
  const asked = useRef({ open, label: confirmLabel, at: 0 })
  useEffect(() => {
    const another = open && asked.current.open && asked.current.label !== confirmLabel
    asked.current = { open, label: confirmLabel, at: another ? Date.now() : asked.current.at }
    if (another) content.current?.focus()
  }, [open, confirmLabel])
  function change(o: boolean) {
    if (!o) setTyped('') // Cancel too: a dialog opened again asks for the name again
    onOpenChange(o)
  }
  return (
    <RD.Root open={open} onOpenChange={change}>
      <RD.Portal>
        <DialogOverlay className={overlayClass} />
        <RD.Content
          ref={content}
          className={cn(
            'fixed top-[max(0.75rem,10dvh)] left-1/2 z-50 w-[calc(100vw-1.5rem)] max-w-[440px] -translate-x-1/2 sm:top-[22vh] sm:w-[calc(100vw-2rem)]',
            sheetClass,
          )}
          onOpenAutoFocus={(e) => {
            before.current = document.activeElement as HTMLElement | null
            const field = (e.currentTarget as HTMLElement | null)?.querySelector<HTMLElement>('input')
            e.preventDefault()
            // Without a field, the dialog itself takes focus: no ring on Cancel the moment it opens.
            ;(field ?? (e.currentTarget as HTMLElement | null))?.focus()
          }}
          // Radix gives the focus back to a trigger; a question is asked without one.
          onCloseAutoFocus={(e) => {
            if (!before.current || before.current === document.body) return
            e.preventDefault()
            giveFocusBack(before.current)
          }}
          tabIndex={-1}
        >
          <Form
            onSend={() => {
              if (Date.now() - asked.current.at > 600) onConfirm()
            }}
          >
            <div className="flex flex-col gap-4 p-5 sm:p-6">
              <div>
                <RD.Title className="flex items-center gap-2 text-title leading-snug font-semibold tracking-[-0.015em] wrap-anywhere text-fg">
                  {warning && <TriangleAlert className="size-[18px] shrink-0 text-danger" aria-hidden />}
                  {title}
                </RD.Title>
                {description && <RD.Description className="mt-1.5 text-body leading-relaxed text-pretty text-fg-muted">{description}</RD.Description>}
              </div>
              {children}
              {confirmText && (
                <Field
                  htmlFor="confirm-name"
                  label={
                    <span className="text-caption font-normal text-fg-muted">
                      Type <span className="font-mono font-medium wrap-anywhere text-fg">{confirmText}</span> to confirm
                    </span>
                  }
                  wants={typed !== confirmText && (typed ? 'That is another name' : 'Type the name')}
                >
                  <Input id="confirm-name" autoComplete="off" spellCheck={false} value={typed} onChange={(e) => setTyped(e.target.value)} />
                </Field>
              )}
            </div>
            <div className="flex flex-col gap-3 px-5 pt-2 pb-5 sm:px-6 sm:pb-6">
              <div className="flex items-center justify-end gap-2">
                <Button onClick={() => change(false)}>
                  Cancel
                </Button>
                <Button type="submit" variant={danger ? 'danger' : 'primary'} loading={loading}>
                  {confirmLabel}
                </Button>
              </div>
              {under}
            </div>
          </Form>
        </RD.Content>
      </RD.Portal>
    </RD.Root>
  )
}
