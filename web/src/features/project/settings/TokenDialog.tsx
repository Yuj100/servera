import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { CodeBlock, CodeTabs } from '@/components/ui/CopyField'
import { DialogCancel, DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { Form, Wanted } from '@/components/ui/Form'
import { FormError } from '@/components/ui/FormError'
import { Field, Input, Select } from '@/components/ui/Input'
import { ProjectAccess } from '@/features/settings/ProjectAccess'
import { cn } from '@/lib/cn'
import { shortDate } from '@/lib/format'
import { useCreateToken, useProjects } from '@/lib/queries'
import { useWorkspace } from '@/lib/workspace'
import { accessFor, EXPIRES, waysToUse, type Access } from './tokens'

/**
 * Making a token: its name, what it may do and until when; then the token itself, once. It is for one
 * project, or without `projectId` for those that are chosen.
 */
export function TokenDialog({ projectId, open, onClose, onMade }: { projectId?: string; open: boolean; onClose: () => void; onMade: (id: string) => void }) {
  const projects = useProjects().data ?? []
  const [name, setName] = useState('')
  const [picked, setPicked] = useState<Access>()
  const [days, setDays] = useState<number>(90)
  /** null: every project, later ones too. */
  const [only, setOnly] = useState<string[] | null>(projectId ? [projectId] : null)
  const { workspaces } = useWorkspace()
  const home = projects.find((p) => p.id === projectId)?.workspaceId
  const access = accessFor(
    workspaces.filter((w) => !home || w.id === home).flatMap((w) => w.role ?? []),
    !!projectId,
  )
  const { role, hint } = access.find((a) => a.role === picked) ?? access[0]
  // The dialog shows a failure itself.
  const create = useCreateToken({ silent: true })
  const made = create.data
  const [seen, setSeen] = useState(false)
  const close = () => {
    onClose()
    if (!made) return
    setSeen(true)
    onMade(made.id)
    // Forgotten once the dialog has gone: it is never shown again.
    setTimeout(create.reset, 300)
  }
  return (
    // Left while the token was made, it comes back with it: a token is shown only once, and is not
    // closed by a click beside it.
    <DialogRoot open={open || (!!made && !seen)} onOpenChange={(o) => !o && !made && close()}>
      <DialogContent title={made ? 'Copy Your Token' : 'Create Token'} description={made && 'It is not shown again.'}>
        <DialogStep step={made ? 'made' : 'form'}>
          {made ? (
            <>
              <WaysToUse token={made.token} />
              {made.expiresAt && <p className="mt-2 text-caption text-fg-muted">Works until {shortDate(made.expiresAt)}</p>}
              <DialogFooter>
                <DialogCancel variant="primary" onClick={close}>Done</DialogCancel>
              </DialogFooter>
            </>
          ) : (
            <Form
              className="flex flex-col gap-5"
              onChange={() => create.isError && create.reset()}
              onSend={() => create.mutate({ name: name.trim(), role, projects: only ?? [], expiresInDays: days })}
            >
              <Field label="Name" htmlFor="token-name" wants={!name.trim() && 'Enter a name'}>
                <Input id="token-name" maxLength={100} autoComplete="off" placeholder="GitHub Actions" value={name} onChange={(e) => setName(e.target.value)} />
              </Field>
              <div className="grid grid-cols-2 gap-x-3 gap-y-2">
                {access.length > 1 && (
                  <Field label="Access" htmlFor="token-access">
                    <Select id="token-access" aria-describedby="token-access-hint" value={role} onChange={(e) => setPicked(e.target.value as Access)}>
                      {access.map((a) => (
                        <option key={a.role} value={a.role}>
                          {a.label}
                        </option>
                      ))}
                    </Select>
                  </Field>
                )}
                <Field label="Expires" htmlFor="token-expires" className={cn(access.length === 1 && 'col-span-2')}>
                  <Select id="token-expires" value={days} onChange={(e) => setDays(Number(e.target.value))}>
                    {EXPIRES.map(([d, label]) => (
                      <option key={d} value={d}>
                        {label}
                      </option>
                    ))}
                  </Select>
                </Field>
                {access.length > 1 && (
                  <p id="token-access-hint" className="col-span-2 text-caption text-pretty text-fg-subtle">
                    {hint}
                  </p>
                )}
              </div>
              {!projectId && (
                <Wanted wants={only?.length === 0 && 'Choose a project'}>
                  <ProjectAccess projects={projects} value={only} onChange={setOnly} />
                </Wanted>
              )}
              <FormError error={create.error} />
              <DialogFooter>
                <DialogCancel onClick={close} />
                <Button type="submit" variant="primary" loading={create.isPending}>
                  Create
                </Button>
              </DialogFooter>
            </Form>
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}

function WaysToUse({ token }: { token: string }) {
  const ways = waysToUse(token, window.location.origin)
  const [way, setWay] = useState<keyof typeof ways>('token')
  return (
    <CodeBlock
      code={ways[way]}
      lang={way === 'shell' ? 'shell' : way === 'agent' ? 'json' : 'text'}
      wrap={way === 'token'}
      tabs={
        <CodeTabs
          value={way}
          onChange={setWay}
          tabs={[
            ['token', 'Token'],
            ['shell', 'Terminal'],
            ['agent', 'Agent'],
          ]}
        />
      }
    />
  )
}
