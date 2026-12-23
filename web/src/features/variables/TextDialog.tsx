import { useMemo, useRef, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { errorMessage } from '@/lib/api'
import { cn } from '@/lib/cn'
import { pluralize } from '@/lib/format'
import type { References, VariablesPatch } from '@/lib/types'
import { counts, fromText, type VariableList } from './model'
import { useUnsaved } from './useUnsaved'
import { ValueField } from './ValueField'

export interface TextDraft {
  /** The list as it was when the text was made: what someone else adds meanwhile is not a line that is gone. */
  from: VariableList
  text: string
}

/**
 * The whole list as the text of a .env file. A line that is gone deletes its variable; what would
 * change is said before it is saved.
 */
export function TextDialog({
  draft: { from, text: before },
  refs,
  selfId,
  onSave,
  onClose,
}: {
  draft: TextDraft
  refs: References | undefined
  selfId?: string
  onSave: (patch: VariablesPatch) => Promise<unknown>
  /** With what was typed, unless it was saved or dropped on purpose. */
  onClose: (unsaved?: TextDraft) => void
}) {
  const field = useRef<HTMLTextAreaElement>(null)
  const [text, setText] = useState(before)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const { patch, errors } = useMemo(() => fromText(from, text), [from, text])
  useUnsaved(text !== before)
  const n = counts(from, patch)
  const todo = [n.added && `${n.added} to add`, n.updated && `${n.updated} to change`, n.deleted && `${n.deleted} to delete`].filter(Boolean).join(', ')
  const wrong = errors.length > 0 && `Line ${errors[0].line}: ${errors[0].why}${errors.length > 1 ? `, and ${pluralize(errors.length - 1, 'more line')}` : ''}`
  const save = async () => {
    if (saving) return
    if (errors.length > 0) return field.current?.focus()
    if (!todo) return onClose()
    setSaving(true)
    try {
      await onSave(patch)
      onClose()
    } catch (e) {
      setError(errorMessage(e))
      setSaving(false)
      field.current?.focus()
    }
  }
  return (
    <DialogRoot open onOpenChange={(o) => !o && onClose(todo || errors.length > 0 ? { from, text } : undefined)}>
      <DialogContent title="Edit as Text" size="xl">
        <div onKeyDown={(e) => (e.metaKey || e.ctrlKey) && e.key === 'Enter' && void save()}>
          <ValueField
            ref={field}
            lines
            lang="env"
            value={text}
            onChange={(t) => {
              setText(t)
              setError('')
            }}
            refs={refs}
            selfId={selfId}
            label="Variables as text"
            placeholder="NAME=value"
            className="h-[min(420px,50dvh)] max-h-none"
          />
          <DialogFooter>
            <p role="status" className={cn('min-w-0 flex-1 text-caption', error || wrong ? 'text-danger' : 'text-fg-muted')}>
              {error || wrong || todo}
            </p>
            <DialogCancel onClick={() => onClose()} />
            <Button variant="primary" loading={saving} onClick={() => void save()}>
              Save
            </Button>
          </DialogFooter>
        </div>
      </DialogContent>
    </DialogRoot>
  )
}
