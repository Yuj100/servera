import { Fact, Facts } from '@/components/Fact'
import { CodeBlock } from '@/components/ui/CopyField'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { auditActor, auditDetails, auditSentence } from '@/lib/auditLog'
import { absoluteTime } from '@/lib/format'
import type { AuditEntry } from '@/lib/types'

/** One entry in full: what its line has no room for. */
export function EntryDialog({ open, entry: e, onClose }: { open: boolean; entry?: AuditEntry; onClose: () => void }) {
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      {e && (
        <DialogContent title={`${auditActor(e)} ${auditSentence(e)}`}>
          <Entry entry={e} />
        </DialogContent>
      )}
    </DialogRoot>
  )
}

function Entry({ entry: e }: { entry: AuditEntry }) {
  const { facts, more } = auditDetails(e)
  const { name, email, kind, token, agent } = e.actor
  const by = [name, email].filter(Boolean).join(' · ')
  const all: Array<[string, string | undefined]> = [
    ['When', absoluteTime(e.at)],
    ['Who', by],
    [kind === 'device' ? 'In the app on' : 'With', token],
    ['Agent', agent && !token?.includes(agent) ? agent : undefined],
    ['Project', e.project],
    ...facts,
  ]
  return (
    <div className="flex flex-col gap-5">
      <Facts className="-my-2">
        {all.map(([label, value]) => (
          <Fact key={label} name={label}>
            {value}
          </Fact>
        ))}
      </Facts>
      {more && <CodeBlock title="As stored" lang="json" code={more} />}
    </div>
  )
}
