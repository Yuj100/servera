import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { DialogBack, DialogFooter } from '@/components/ui/Dialog'
import { DoneButton } from '@/components/ui/DoneButton'
import { Form } from '@/components/ui/Form'
import { Field, Input, Select } from '@/components/ui/Input'
import { ProblemNote } from '@/components/ui/ProblemNote'
import { api } from '@/lib/api'
import { keys, meQuery } from '@/lib/queries'
import type { NotificationSettings } from '@/lib/types'
import { securityFor, type Security } from './smtp'
import { useTested } from './useTested'

const SECURITY: ReadonlyArray<{ value: Security; label: string }> = [
  { value: 'starttls', label: 'STARTTLS' },
  { value: 'tls', label: 'TLS' },
  { value: 'none', label: 'None' },
]

/** The email server, filled in with what is stored. Its password is never sent back, so it is only asked for again when it is for another account. */
export function SmtpForm({
  smtp,
  backLabel,
  onBack,
  onSaved,
  over,
  aside,
}: {
  smtp: NotificationSettings['smtp']
  backLabel: 'Back' | 'Cancel'
  onBack: () => void
  onSaved: () => void
  /** What goes with the actions, as in DialogFooter. */
  over?: ReactNode
  aside?: ReactNode
}) {
  const qc = useQueryClient()
  const me = useQuery(meQuery).data?.user.email
  const [host, setHost] = useState(smtp.host ?? '')
  const [port, setPort] = useState(String(smtp.port ?? 587))
  const [username, setUsername] = useState(smtp.username ?? '')
  const [password, setPassword] = useState('')
  // These two follow what is typed above them until someone says otherwise.
  const [from, setFrom] = useState(smtp.from)
  const [tls, setTls] = useState(smtp.tls && smtp.tls !== securityFor(String(smtp.port)) ? smtp.tls : undefined)
  const sender = from ?? (username.includes('@') ? username : '')
  const security = tls ?? securityFor(port)
  const kept = smtp.configured && !!smtp.username && host.trim() === smtp.host && username.trim() === smtp.username
  const input = { host: host.trim(), port: Number(port), username: username.trim(), password, from: sender.trim(), tls: security }
  const tested = useTested({
    test: () => api.checkSMTP(input),
    save: async () => {
      await api.putSMTP(input)
      // Known on the page and to the other steps by the time the form says that the test was sent.
      await qc.invalidateQueries({ queryKey: keys.notifications })
    },
    onSaved,
  })
  const edit = (set: (v: string) => void) => (e: { target: { value: string } }) => {
    set(e.target.value)
    tested.clear()
  }
  return (
    <Form
      className="flex flex-col gap-5"
      onSend={() => tested.run('test')}
    >
      <Field label="Host" htmlFor="smtp-host" wants={!input.host && 'Enter the host'}>
        <Input id="smtp-host" spellCheck={false} autoCapitalize="none" autoComplete="off" placeholder="smtp.example.com" value={host} onChange={edit(setHost)} />
      </Field>
      <div className="grid grid-cols-2 gap-4">
        <Field label="Port" htmlFor="smtp-port" wants={!(input.port > 0 && input.port < 65536) && 'From 1 to 65535'}>
          <Input id="smtp-port" inputMode="numeric" autoComplete="off" value={port} onChange={edit((v) => setPort(v.replace(/\D/g, '')))} />
        </Field>
        <Field label="Security" htmlFor="smtp-tls">
          <Select id="smtp-tls" value={security} onChange={edit((v) => setTls(v as Security))}>
            {SECURITY.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <Field label="Username" htmlFor="smtp-user">
        <Input id="smtp-user" autoComplete="off" autoCapitalize="none" spellCheck={false} value={username} onChange={edit(setUsername)} />
      </Field>
      <Field label="Password" htmlFor="smtp-pass" wants={!!input.username && !password && !kept && 'Enter the password'}>
        <Input id="smtp-pass" type="password" autoComplete="new-password" placeholder={kept ? 'Unchanged' : undefined} value={password} onChange={edit(setPassword)} />
      </Field>
      <Field label="From" htmlFor="smtp-from" wants={!input.from.includes('@') && 'Enter an address'} hint={me && `The test goes to ${me}.`}>
        <Input id="smtp-from" type="email" autoComplete="off" placeholder="servera@example.com" value={sender} onChange={edit(setFrom)} />
      </Field>
      {tested.problem && <ProblemNote problem={tested.problem.is} raw={tested.problem.raw} />}
      <DialogFooter over={over} aside={aside}>
        <DialogBack label={backLabel} onClick={onBack} />
        {tested.problem?.raw && (
          <Button disabled={tested.busy} onClick={() => tested.run('anyway')}>
            Save Anyway
          </Button>
        )}
        <DoneButton type="submit" variant="primary" done={tested.arrived} doneLabel="Sent" loading={tested.busy}>
          Test and Save
        </DoneButton>
      </DialogFooter>
    </Form>
  )
}
