import { useMutation } from '@tanstack/react-query'
import { ChevronDown, ChevronUp, Ellipsis } from 'lucide-react'
import { lazy, Suspense, useRef, useState, type ReactNode } from 'react'
import { Closer } from '@/components/Closer'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Done } from '@/components/ui/DoneButton'
import { PageError } from '@/components/ui/EmptyState'
import { IconButton } from '@/components/ui/IconButton'
import { MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { useFlash } from '@/lib/motion'
import type { MongoDocument } from '@/lib/types'
import type { Mark } from './Editor'
import { JsonTree } from './JsonTree'
import { LoadingLines } from './Loading'
import { Refused } from './Refused'
import { shellText } from './shell'
import { readDocument } from './shellRead'

const Editor = lazy(() => import('./Editor'))

/** One document over the page: read as a tree, written as text in the shell's notation. */
export function DocumentPage({
  title,
  doc,
  failed,
  start,
  edit,
  onSave,
  onStep,
  menu,
  onClose,
}: {
  title: ReactNode
  /** Undefined while it is on its way, and for a new one. */
  doc?: MongoDocument
  failed?: { message: string; onRetry: () => void }
  /** The text of a new document. */
  start?: string
  /** It was opened to be written: when that is done it closes. */
  edit?: boolean
  /** Takes the document as Extended JSON. Without it a document is only read. */
  onSave?: (json: string) => Promise<unknown>
  onStep?: { previous?: () => void; next?: () => void }
  menu?: ReactNode
  onClose: () => void
}) {
  const [text, setText] = useState(() => start ?? (edit && doc ? shellText(doc) : undefined))
  const [was, setWas] = useState(text)
  const [mark, setMark] = useState<Mark>()
  const [asking, setAsking] = useState<'stop' | 'close'>()
  const [saved, flash] = useFlash()
  const editButton = useRef<HTMLButtonElement>(null)
  const writing = text !== undefined
  const save = useMutation({
    // What went wrong is said above the text.
    meta: { silent: true },
    mutationFn: async (json: string) => onSave?.(json),
    onSuccess: () => {
      end()
      if (start === undefined) flash()
    },
  })
  const end = () => {
    if (start !== undefined || edit) return onClose()
    setText(undefined)
    // The keyboard goes back to where it came from.
    setTimeout(() => editButton.current?.focus())
  }
  const stop = () => {
    save.reset()
    end()
  }
  const submit = () => {
    if (text === undefined || save.isPending) return
    if (start === undefined && text === was) return stop()
    const read = readDocument(text)
    if ('problem' in read) return setMark({ ...read.problem.at!, text: read.problem.text })
    save.mutate(read.json)
  }
  // What was written is not thrown away by one key.
  const leave = (how: 'stop' | 'close') => {
    if (writing && text !== was) setAsking(how)
    else if (how === 'stop') stop()
    else onClose()
  }
  const json = doc && JSON.stringify(doc)

  return (
    <Closer
      title={title}
      onClose={() => leave('close')}
      aside={
        writing ? (
          <span className="flex shrink-0 gap-2">
            <Button onClick={stop}>Cancel</Button>
            <Button variant="primary" loading={save.isPending} onClick={submit}>
              {start === undefined ? 'Save' : 'Add'}
            </Button>
          </span>
        ) : (
          <>
            {saved && (
              <span className="mr-2 flex">
                <Done>Saved</Done>
              </span>
            )}
            {onSave && doc && (
              <Button
                ref={editButton}
                className="mr-1"
                onClick={() => {
                  setWas(shellText(doc))
                  setText(shellText(doc))
                }}
              >
                Edit
              </Button>
            )}
            {onStep && (
              <>
                <IconButton label="Previous Document" disabled={!onStep.previous} onClick={onStep.previous}>
                  <ChevronUp className="size-[18px]" />
                </IconButton>
                <IconButton label="Next Document" disabled={!onStep.next} onClick={onStep.next}>
                  <ChevronDown className="size-[18px]" />
                </IconButton>
              </>
            )}
            {menu && (
              <MenuRoot>
                <MenuTrigger asChild>
                  <IconButton label="More" tooltip={false}>
                    <Ellipsis className="size-[18px]" />
                  </IconButton>
                </MenuTrigger>
                <MenuContent align="end">{menu}</MenuContent>
              </MenuRoot>
            )}
          </>
        )
      }
    >
      {writing ? (
        <div className="flex h-full flex-col">
          {save.isError && <Refused error={save.error} className="mx-auto w-full max-w-[920px] px-5 pt-1" />}
          <div className="min-h-0 flex-1 [&_.cm-content]:mx-auto! [&_.cm-content]:max-w-[920px] [&_.cm-content]:pb-(--foot)">
            <Suspense>
              <Editor
                label="Document"
                language="mongo"
                start={text}
                // Before the first field, or where it goes in a new one.
                caret={4}
                fill
                mark={mark}
                onChange={(t) => {
                  setText(t)
                  setMark(undefined)
                }}
                onSave={submit}
                onRun={submit}
                onEscape={() => leave('stop')}
              />
            </Suspense>
          </div>
        </div>
      ) : failed ? (
        <PageError className="h-full" title="The document could not be read" {...failed} />
      ) : (
        <div className="h-full overflow-y-auto">
          <div className="mx-auto w-full max-w-[920px] px-5 pt-4 pb-(--foot)">{doc && json ? <JsonTree key={json} value={doc} expand={json.length < 6000 ? 'all' : 'auto'} /> : <LoadingLines lines={12} />}</div>
        </div>
      )}
      <ConfirmDialog
        open={!!asking}
        onOpenChange={() => setAsking(undefined)}
        title="Discard what you wrote?"
        confirmLabel="Discard"
        danger
        onConfirm={() => {
          setAsking(undefined)
          if (asking === 'stop') stop()
          else onClose()
        }}
      />
    </Closer>
  )
}
