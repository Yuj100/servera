import { useState } from 'react'
import { BranchPicker, RepoPicker } from '@/components/RepoPicker'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { checkImage } from './checks'
import { DialogForm } from './DialogForm'
import { useSave } from './useSettings'

/** Another source for the service: it is what the next deployment is made of. */
export function ConnectDialog({ kind, onClose }: { kind: 'repo' | 'image' | null; onClose: () => void }) {
  // Kept while the dialog closes, so it does not turn into the other one.
  const [shown, setShown] = useState(kind)
  if (kind && kind !== shown) setShown(kind)
  return (
    <DialogRoot open={kind !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={shown === 'image' ? 'Use an Image' : 'Use a Repository'}>
        {shown === 'image' ? <UseImage onDone={onClose} /> : <RepoForm onDone={onClose} />}
      </DialogContent>
    </DialogRoot>
  )
}

function RepoForm({ onDone }: { onDone: () => void }) {
  const save = useSave()
  const [repo, setRepo] = useState('')
  const [branch, setBranch] = useState('')
  return (
    <DialogForm
      submit="Use Repository"
      disabled={!repo}
      onDone={onDone}
      onSubmit={() => save.mutateAsync((c) => ({ ...c, source: { ...c.source, type: 'repo', repo, branch, image: '', autoDeploy: true } }))}
    >
      <Field label="Repository" htmlFor="connect-repo">
        <RepoPicker
          id="connect-repo"
          value={repo}
          defaultOpen
          onChange={(r, b) => {
            setRepo(r)
            setBranch(b ?? '')
          }}
        />
      </Field>
      {repo && (
        <Field label="Branch" htmlFor="connect-branch">
          <BranchPicker id="connect-branch" variant="field" repo={repo} value={branch} onChange={setBranch} />
        </Field>
      )}
    </DialogForm>
  )
}

function UseImage({ onDone }: { onDone: () => void }) {
  const save = useSave()
  return (
    <ImageForm
      submit="Use Image"
      onDone={onDone}
      onSave={(image) => save.mutateAsync((c) => ({ ...c, source: { ...c.source, type: 'image', image, autoDeploy: false } }))}
    />
  )
}

/** A dialog's form that asks for an image's name. */
export function ImageForm({ now = '', submit, onSave, onDone }: { now?: string; submit?: string; onSave: (image: string) => Promise<unknown>; onDone: () => void }) {
  const [text, setText] = useState(now)
  const [left, setLeft] = useState(false)
  const image = text.trim()
  const wrong = checkImage(image)
  return (
    <DialogForm submit={submit} disabled={!image || !!wrong} onDone={onDone} onSubmit={() => onSave(image)}>
      <Field label="Image" htmlFor="connect-image" error={left ? wrong : undefined}>
        <Input
          id="connect-image"
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="none"
          placeholder="ghcr.io/owner/app:latest"
          className="font-mono"
          value={text}
          aria-invalid={(left && !!wrong) || undefined}
          onChange={(e) => {
            setText(e.target.value)
            setLeft(false)
          }}
          onBlur={() => setLeft(true)}
        />
      </Field>
    </DialogForm>
  )
}

/** Asks before a service is left without a source. What was set for the old one goes with it. */
export function DisconnectDialog({ name, service, open, onOpenChange }: { name: string; service: string; open: boolean; onOpenChange: (open: boolean) => void }) {
  const save = useSave()
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o)
        if (!o) save.reset()
      }}
      title={`Disconnect ${name}?`}
      description={`${service} keeps running. Nothing new can be deployed until it has another source.`}
      confirmLabel="Disconnect"
      danger
      loading={save.isPending}
      onConfirm={() =>
        save.mutate(
          (c) => ({ ...c, source: { ...c.source, type: '', repo: '', branch: '', image: '', autoDeploy: false, waitForCI: undefined, rootDir: undefined, watchPaths: undefined } }),
          { onSuccess: () => onOpenChange(false) },
        )
      }
    >
      {save.error && (
        <p role="alert" className="text-caption text-danger">
          {errorMessage(save.error)}
        </p>
      )}
    </ConfirmDialog>
  )
}
