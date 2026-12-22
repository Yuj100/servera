import { useState } from 'react'
import { RepoList } from '@/components/RepoPicker'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Input'
import { errorMessage } from '@/lib/api'
import { checkImage } from './checks'
import { DialogForm } from './DialogForm'
import { useSave, useSettings } from './useSettings'

/** What is asked about a service's source: which one instead, or whether it may go. */
export type Asked = { kind: 'repo' | 'image' } | { kind: 'disconnect'; name: string }

/**
 * Another source for the service, or none: it is what the next deployment is made of. The pane is that
 * of the new source as soon as one is picked, so the dialogs stand beside it: they say what went wrong.
 */
export function SourceDialogs({ asked, onClose }: { asked: Asked | null; onClose: () => void }) {
  // Kept while the dialog closes, so it does not turn into another one.
  const [shown, setShown] = useState(asked)
  if (asked && asked !== shown) setShown(asked)
  return (
    <>
      <DialogRoot open={asked?.kind === 'repo' || asked?.kind === 'image'} onOpenChange={(o) => !o && onClose()}>
        <DialogContent title={shown?.kind === 'image' ? 'Use an Image' : 'Use a Repository'}>
          {shown?.kind === 'image' ? <UseImage onDone={onClose} /> : <UseRepository onDone={onClose} />}
        </DialogContent>
      </DialogRoot>
      <DisconnectDialog name={shown?.kind === 'disconnect' ? shown.name : ''} open={asked?.kind === 'disconnect'} onClose={onClose} />
    </>
  )
}

/** The one that is picked is the source, on its default branch; another branch is chosen in the pane. */
function UseRepository({ onDone }: { onDone: () => void }) {
  const save = useSave()
  const [picked, setPicked] = useState<string>()
  const pick = (repo: string, branch = '') => {
    if (save.isPending) return
    setPicked(repo)
    save.mutate((c) => ({ ...c, source: { ...c.source, type: 'repo', repo, branch, image: '', autoDeploy: true } }), { onSuccess: onDone })
  }
  return (
    <>
      <RepoList dialog busy={save.isPending ? picked : undefined} onPick={pick} />
      {save.error && (
        <p role="alert" className="mt-3 text-caption break-words text-danger">
          {errorMessage(save.error)}
        </p>
      )}
    </>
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
function DisconnectDialog({ name, open, onClose }: { name: string; open: boolean; onClose: () => void }) {
  const { ctx } = useSettings()
  const save = useSave()
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(o) => {
        if (o) return
        onClose()
        save.reset()
      }}
      title={`Disconnect ${name}?`}
      description={`${ctx.node.service.name} keeps running. Nothing new can be deployed until it has another source.`}
      confirmLabel="Disconnect"
      danger
      loading={save.isPending}
      onConfirm={() =>
        save.mutate(
          (c) => ({ ...c, source: { ...c.source, type: '', repo: '', branch: '', image: '', autoDeploy: false, waitForCI: undefined, rootDir: undefined, watchPaths: undefined } }),
          { onSuccess: onClose },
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
