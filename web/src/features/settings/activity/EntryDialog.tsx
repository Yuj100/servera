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
          <Facts entry={e} />
        </DialogContent>
      )}
    </DialogRoot>
  )
}

function Facts({ entry: e }: { entry: AuditEntry }) {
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
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 text-body">
        {all.map(
          ([label, value]) =>
            value && (
              <div key={label} className="contents">
                <dt className="text-fg-muted">{label}</dt>
                <dd className="[overflow-wrap:anywhere]">{value}</dd>
              </div>
            ),
        )}
      </dl>
      {more && <CodeBlock title="As stored" code={more} />}
    </div>
  )
}
