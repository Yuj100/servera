import { X } from 'lucide-react'
import { useState } from 'react'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { IconButton } from '@/components/ui/IconButton'
import { Input } from '@/components/ui/Input'
import { settingLabel } from '@/lib/changes'
import { cn } from '@/lib/cn'
import { withValue } from './config'
import { DialogForm } from './DialogForm'
import { SettingRow } from './fields'
import { cleanRoot, filterSuggestions, watchSuggestions } from './pathSuggestions'
import { SuggestPopover } from './Suggest'
import { useRepoTree } from './useRepoTree'
import { comboboxProps, useSuggest } from './useSuggest'
import { useSave, useSettings, useWaiting } from './useSettings'

/** Which files a push has to change to be deployed: gitignore patterns, set in a dialog. */
export function WatchPathsRow() {
  const { config, canEdit } = useSettings()
  const [open, setOpen] = useState(false)
  const paths = config.source.watchPaths ?? []
  const root = cleanRoot(config.source.rootDir)
  // Without a pattern it is the directory that is built.
  const only = paths.length === 0 ? root && `/${root}` : paths.length === 1 && paths[0]
  return (
    <>
      <SettingRow
        id="source.watchPaths"
        title={settingLabel('source.watchPaths')}
        waiting={useWaiting(['source.watchPaths'])}
        value={only ? <span className="font-mono text-caption">{only}</span> : paths.length === 0 ? 'Everything' : `${paths.length} patterns`}
        onPress={canEdit || paths.length > 1 ? () => setOpen(true) : undefined}
      />
      <DialogRoot open={open} onOpenChange={setOpen}>
        <DialogContent
          title="Watch Paths"
          description={`A push is deployed only when it changes a file that matches. Without a pattern, ${root ? `every push that changes /${root} is` : 'every push is'}.`}
        >
          <PatternsForm onDone={() => setOpen(false)} />
        </DialogContent>
      </DialogRoot>
    </>
  )
}

function PatternsForm({ onDone }: { onDone: () => void }) {
  const { config, canEdit } = useSettings()
  const save = useSave()
  const tree = useRepoTree()
  const [paths, setPaths] = useState(config.source.watchPaths ?? [])
  const [text, setText] = useState('')
  const typed = text.trim()
  const withTyped = typed && !paths.includes(typed) ? [...paths, typed] : paths
  const items = filterSuggestions(watchSuggestions(tree.folders, config.source.rootDir), text, paths)
  const suggest = useSuggest(items, (s) => {
    setPaths([...paths, s])
    setText('')
  })
  return (
    <DialogForm onDone={onDone} onSubmit={() => save.mutateAsync((c) => withValue(c, 'source.watchPaths', withTyped))}>
      <div className="flex flex-col gap-2">
        {canEdit && (
          <SuggestPopover suggest={suggest} items={items} label="Patterns from the repository" mono footer={tree.note}>
            <Input
              aria-label="Pattern"
              placeholder="Add a pattern, like /apps/api/**"
              className="font-mono placeholder:font-sans"
              spellCheck={false}
              autoComplete="off"
              autoCapitalize="none"
              value={text}
              {...comboboxProps(suggest)}
              onFocus={tree.read}
              onChange={(e) => {
                setText(e.target.value)
                suggest.show(true)
              }}
              onBlur={() => suggest.show(false)}
              onKeyDown={(e) => {
                if (suggest.onKeyDown(e)) return
                // Enter adds the pattern; on an empty field it saves, as in any form.
                if (e.key === 'Enter' && typed) {
                  e.preventDefault()
                  setPaths(withTyped)
                  setText('')
                  suggest.show(false)
                }
              }}
            />
          </SuggestPopover>
        )}
        {paths.length > 0 && (
          <ul aria-label="Patterns" className="-mb-2 flex flex-col">
            {paths.map((p) => (
              <li key={p} className={cn('flex h-10 items-center gap-2', canEdit && 'pl-3.5')}>
                <span className="min-w-0 flex-1 truncate font-mono text-caption" title={p}>
                  {p}
                </span>
                {canEdit && (
                  <IconButton label={`Remove ${p}`} tooltip={false} size="sm" onClick={() => setPaths(paths.filter((x) => x !== p))}>
                    <X className="size-4" />
                  </IconButton>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </DialogForm>
  )
}
