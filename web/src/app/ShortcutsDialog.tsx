import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Kbd } from '@/components/ui/Kbd'
import { isMac, modKey } from '@/lib/platform'

const SHIFT = isMac ? '⇧' : 'Shift'
const ENTER = isMac ? '↩' : 'Enter'

const shortcuts: Array<{ keys: string[]; does: string }> = [
  { keys: [modKey, 'K'], does: 'Search' },
  { keys: [SHIFT, modKey, 'K'], does: 'Add' },
  { keys: ['1–9'], does: 'Go to a place in the bar' },
  { keys: ['Esc'], does: 'Step back' },
  { keys: [SHIFT, ENTER], does: 'Deploy changes' },
  { keys: ['/'], does: 'Filter logs or variables' },
  { keys: [modKey, ENTER], does: 'Run a query' },
  { keys: ['Esc', 'Tab'], does: 'Leave an editor' },
  { keys: [isMac ? '⌃' : 'Ctrl', SHIFT, 'Esc'], does: 'Leave the terminal' },
  { keys: ['?'], does: 'Show these shortcuts' },
]

export function ShortcutsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Keyboard Shortcuts">
        <dl className="-my-1">
          {shortcuts.map((s) => (
            <div key={s.does} className="flex h-9 items-center justify-between gap-4">
              <dt className="text-body">{s.does}</dt>
              <dd className="flex shrink-0 gap-1">
                {s.keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </dd>
            </div>
          ))}
        </dl>
      </DialogContent>
    </DialogRoot>
  )
}
