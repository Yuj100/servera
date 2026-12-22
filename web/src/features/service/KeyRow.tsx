import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { KEYS, type TerminalKey } from './terminalKeys'

const FACES: Record<(typeof KEYS)[number], [string, ReactNode]> = {
  esc: ['Escape', 'esc'],
  tab: ['Tab', 'tab'],
  ctrl: ['Control', 'ctrl'],
  left: ['Left', <ArrowLeft key="left" />],
  down: ['Down', <ArrowDown key="down" />],
  up: ['Up', <ArrowUp key="up" />],
  right: ['Right', <ArrowRight key="right" />],
}

/** The keys a program needs and a phone's keyboard does not have. Control stays down for the next key. */
export function KeyRow({ ctrl, onCtrl, onKey }: { ctrl: boolean; onCtrl: () => void; onKey: (key: TerminalKey) => void }) {
  return (
    <div role="toolbar" aria-label="Keys" className="-ml-5 hidden shrink-0 justify-center gap-1 px-2 py-1.5 sm:-ml-15 pointer-coarse:flex">
      {KEYS.map((k) => {
        const [name, face] = FACES[k]
        return (
          <button
            key={k}
            type="button"
            aria-label={name}
            aria-pressed={k === 'ctrl' ? ctrl : undefined}
            // The terminal keeps the focus, and with it the keyboard stays open.
            onPointerDown={(e) => e.preventDefault()}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => (k === 'ctrl' ? onCtrl() : onKey(k))}
            className={cn(
              'flex h-10 max-w-20 min-w-0 flex-1 items-center justify-center rounded-control font-mono text-caption transition-colors [&>svg]:size-4',
              k === 'ctrl' && ctrl ? 'bg-accent text-accent-fg' : 'bg-surface-2 active:bg-surface-3',
            )}
          >
            {face}
          </button>
        )
      })}
    </div>
  )
}
