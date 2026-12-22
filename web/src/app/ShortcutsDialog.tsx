import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Kbd } from '@/components/ui/Kbd'
import { isMac, modKey } from '@/lib/platform'

const shortcuts: Array<{ keys: string[]; label: string }> = [
  { keys: [modKey, 'K'], label: 'Search projects, services and settings' },
  { keys: [isMac ? '⇧' : 'Shift', modKey, 'K'], label: 'Add to this project, or a new project' },
  { keys: ['/'], label: 'Filter the list or the logs in view' },
  { keys: ['1–5'], label: 'Switch tabs in the panel' },
  { keys: ['Esc'], label: 'Close what is on top' },
  { keys: ['?'], label: 'Show these shortcuts' },
]

export function ShortcutsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Keyboard Shortcuts">
        <ul className="flex flex-col divide-y divide-border">
          {shortcuts.map((s) => (
            <li key={s.label} className="flex items-center justify-between gap-4 py-2.5 text-body">
              <span className="text-fg-muted">{s.label}</span>
              <span className="flex shrink-0 gap-1">
                {s.keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </span>
            </li>
          ))}
        </ul>
      </DialogContent>
    </DialogRoot>
  )
}
