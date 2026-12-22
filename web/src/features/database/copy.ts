import { toast } from 'sonner'
import { copyText } from '@/lib/clipboard'

/**
 * Copies a text that has to be read first. The clipboard is asked for in the press itself: once the
 * text is here, some browsers no longer let the page write to it.
 */
export async function copyRead(text: Promise<string>, what: string) {
  try {
    if (!navigator.clipboard || typeof ClipboardItem === 'undefined') return void (await copyText(await text, what))
    await navigator.clipboard.write([new ClipboardItem({ 'text/plain': text.then((t) => new Blob([t], { type: 'text/plain' })) })])
    toast.success(`${what} copied`)
  } catch {
    toast.error('Could not copy')
  }
}

/** A result has only the beginning of a long value, and there is no row to read it whole from. */
export const CUT = 'values are cut after 2,000 characters'
export const cutIn = (cut: boolean | undefined) => (cut ? { next: CUT } : {})
