import { Copy } from 'lucide-react'
import { useState } from 'react'
import { Group, Row } from '@/components/Pane'
import { DoneButton, DrawnCheck } from '@/components/ui/DoneButton'
import { useFlash } from '@/lib/motion'
import { AgentMark } from './AgentMark'
import { AGENTS, setUpPrompt } from './agents'
import { ByHandDialog } from './ByHandDialog'

/**
 * The one thing most people come here for: a prompt that has any agent install the CLI, sign in and
 * deploy. Then it waits with them, and says when the agent has arrived.
 */
export function SetUp({ waiting, arrived, onCopied }: { waiting: boolean; arrived?: string; onCopied: () => void }) {
  const [copied, flash] = useFlash()
  const [byHand, setByHand] = useState(false)
  const copy = () =>
    void navigator.clipboard.writeText(setUpPrompt(window.location.origin)).then(() => {
      flash()
      onCopied()
    })
  const says = arrived ? `${arrived} is signed in` : waiting ? 'Now paste it into your agent' : 'Set up any agent in one paste'
  return (
    <Group>
      <div className="ai-edge flex flex-col items-center gap-5 px-5 pt-9 pb-8 text-center">
        <span role="img" aria-label={`Works with ${AGENTS.map((a) => a.name).join(', ')} and others`} className="flex gap-6 max-sm:gap-5">
          {AGENTS.map((a, i) => (
            <span key={`${a.id}-${waiting}`} title={a.name} className={waiting ? 'animate-pop' : undefined} style={{ animationDelay: `${i * 60}ms`, animationFillMode: 'both' }}>
              <AgentMark id={a.id} className="size-8" />
            </span>
          ))}
        </span>
        <h2 aria-live="polite" className="text-title font-semibold tracking-[-0.015em]">
          <span key={says} className="flex animate-label-in items-center justify-center gap-2 [overflow-wrap:anywhere]">
            {arrived && <DrawnCheck className="size-5 shrink-0 text-success" />}
            {says}
          </span>
        </h2>
        <DoneButton variant="primary" size="lg" done={copied} doneLabel="Copied" icon={<Copy className="size-4" />} onClick={copy} className="min-w-40">
          Copy Prompt
        </DoneButton>
      </div>
      <Row title="Set Up by Hand" onPress={() => setByHand(true)} />
      <ByHandDialog open={byHand} onOpenChange={setByHand} />
    </Group>
  )
}
