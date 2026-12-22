import { useState } from 'react'
import { CodeBlock, CodeTabs } from '@/components/ui/CopyField'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Segmented } from '@/components/ui/Tabs'
import { AgentMark } from './AgentMark'
import { AGENTS, agentsFile, MCP_SETTINGS, setUpCommands, setUpWithToken, type Agent } from './agents'

type Way = 'browser' | 'token' | 'file'

const WAYS = [
  ['browser', 'Terminal'],
  ['token', 'Token'],
  ['file', 'AGENTS.md'],
] as const

/** The commands the prompt has an agent run, for each agent, and the note for its repository. */
export function ByHandDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [id, setId] = useState('claude')
  const agent = AGENTS.find((a) => a.id === id)
  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      {/* Its title names the mark that is picked. */}
      <DialogContent size="lg" title={`Set Up ${agent?.name ?? 'Another Agent'}`}>
        <Commands id={id} agent={agent} onPick={setId} />
      </DialogContent>
    </DialogRoot>
  )
}

function Commands({ id, agent, onPick }: { id: string; agent?: Agent; onPick: (id: string) => void }) {
  const [way, setWay] = useState<Way>('browser')
  const origin = window.location.origin
  return (
    <div className="flex flex-col gap-4">
      <Segmented
        label="Agent"
        value={id}
        onChange={onPick}
        className="self-start max-sm:[&>button]:px-2.5"
        options={[
          ...AGENTS.map((a) => ({ value: a.id, name: a.name, label: <AgentMark id={a.id} /> })),
          { value: 'other', name: 'Another Agent', label: <AgentMark id="other" /> },
        ]}
      />
      <CodeBlock
        tabs={<CodeTabs tabs={WAYS} value={way} onChange={setWay} />}
        code={way === 'file' ? agentsFile(origin) : way === 'token' ? setUpWithToken(origin, agent) : setUpCommands(origin, agent)}
        wrap={way === 'file'}
      />
      {way !== 'file' && (agent ? <p className="text-caption text-fg-muted">{agent.where}</p> : <CodeBlock title="Its MCP settings" code={MCP_SETTINGS} />)}
    </div>
  )
}
