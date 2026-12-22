import claude from '@/assets/agents/claude.svg'
import codex from '@/assets/agents/codex.svg'
import cursor from '@/assets/agents/cursor.svg'
import gemini from '@/assets/agents/gemini.svg'
import vscode from '@/assets/agents/vscode.svg'
import windsurf from '@/assets/agents/windsurf.svg'
import { Braces } from 'lucide-react'
import { cn } from '@/lib/cn'

/** Each agent's own mark (assets/agents/README.md): a drawing in its colours, or a shape in one. */
const MARKS: Record<string, { src: string; drawing?: boolean; colour?: string }> = {
  claude: { src: claude, colour: '#d97757' },
  cursor: { src: cursor },
  vscode: { src: vscode, drawing: true },
  codex: { src: codex },
  gemini: { src: gemini, drawing: true },
  windsurf: { src: windsurf },
}

/** An agent's mark, bare like every icon; one without a colour of its own takes the text's. */
export function AgentMark({ id, className = 'size-5' }: { id: string; className?: string }) {
  const m = MARKS[id]
  if (!m) return <Braces aria-hidden className={cn('text-fg-muted', className)} />
  if (m.drawing) return <img src={m.src} alt="" draggable={false} className={cn('select-none', className)} />
  return <span aria-hidden className={cn('inline-block bg-fg mask-contain mask-center mask-no-repeat', className)} style={{ maskImage: `url("${m.src}")`, backgroundColor: m.colour }} />
}
