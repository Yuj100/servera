import { type Action, toast } from 'sonner'
import { useFlash } from './motion'

/** Puts `text` on the clipboard, also on a page served over plain HTTP, where browsers offer no clipboard to write to. */
async function write(text: string) {
  const { clipboard } = navigator as Partial<Navigator>
  if (clipboard) return clipboard.writeText(text)
  const field = document.createElement('textarea')
  field.value = text
  field.readOnly = true
  field.style.cssText = 'position:fixed;opacity:0'
  // Beside the control that was pressed: an open dialog keeps the focus in itself.
  const pressed = document.activeElement
  ;(pressed?.parentElement ?? document.body).append(field)
  field.select()
  const copied = document.execCommand('copy')
  field.remove()
  if (pressed instanceof HTMLElement) pressed.focus({ preventScroll: true })
  if (!copied) throw new Error('Could not copy')
}

/**
 * Copies `text` from a control that cannot show it itself, such as a menu's item, and says so in a
 * toast, with what to do `next` and a button for it. Resolves to whether it was copied.
 */
export async function copyText(text: string, what: string, { next, action }: { next?: string; action?: Action } = {}) {
  try {
    await write(text)
  } catch {
    toast.error('Could not copy')
    return false
  }
  toast.success(`${what} copied${next ? `: ${next}` : ''}`, { action })
  return true
}

/** Copies `value`, and `copied` says so for a moment after. `then` is what waits for it to be copied. */
export function useCopy(value: string, then?: () => void) {
  const [copied, flash] = useFlash()
  const done = () => {
    flash()
    then?.()
  }
  const copy = () => void write(value).then(done, () => toast.error('Could not copy'))
  return { copied, copy }
}
