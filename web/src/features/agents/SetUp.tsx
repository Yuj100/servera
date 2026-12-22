import { Bot, SquareTerminal } from 'lucide-react'
import { useState } from 'react'
import { Row } from '@/components/Pane'
import { DoneButton } from '@/components/ui/DoneButton'
import { MenuItem } from '@/components/ui/Menu'
import { useCopy } from '@/lib/clipboard'
import { setUpPrompt } from './agents'
import { ByHandDialog } from './ByHandDialog'
import { Lead } from './Lead'

/**
 * A prompt that has any agent install the CLI, sign in and deploy. Then the row waits with whoever
 * copied it, and says when the agent has arrived.
 */
export function SetUp({ waiting, arrived, onCopied }: { waiting: boolean; arrived?: string; onCopied: () => void }) {
  const { copied, copy } = useCopy(setUpPrompt(window.location.origin), onCopied)
  const [byHand, setByHand] = useState(false)
  const says = arrived ? `${arrived} is signed in` : waiting ? 'Paste it into your agent' : undefined
  return (
    <>
      <Row
        lead={
          <Lead>
            <Bot />
          </Lead>
        }
        title="New agent"
        note={
          says && (
            <span key={says} className="inline-block animate-label-in">
              {says}
            </span>
          )
        }
        menuLabel="More for a new agent"
        menu={
          <MenuItem icon={<SquareTerminal />} onSelect={() => setByHand(true)}>
            Set Up by Hand…
          </MenuItem>
        }
        className="max-[350px]:gap-1.5"
      >
        <DoneButton size="sm" done={copied} doneLabel="Copied" onClick={copy} className="min-w-25 max-[350px]:min-w-0 max-[350px]:px-2">
          Copy Prompt
        </DoneButton>
      </Row>
      <span aria-live="polite" className="sr-only">
        {says}
      </span>
      <ByHandDialog open={byHand} onOpenChange={setByHand} />
    </>
  )
}
