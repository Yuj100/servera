import { Copy, Pencil } from 'lucide-react'
import { useState } from 'react'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { MenuItem } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { useIsProjectAdmin } from '@/lib/workspace'
import { DatabaseSection } from '../../database/DatabaseSection'
import { Joints } from '../../database/Joints'
import { AutoUpdateRows } from './AutoUpdate'
import { isSet, withValue } from './config'
import { ImageForm } from './ConnectSource'
import { Advanced, SettingRow, TextRow } from './fields'
import { NewerImageRow } from './ImageUpdate'
import { PasswordRow } from './Password'
import { RestartRows } from './Restart'
import { dataCheck, useImageUpdate } from './useImageUpdate'
import { useSave, useSettings, useWaiting } from './useSettings'

/** What only a database has. What it is made of comes from features/database; how it is kept is here. */
export function DatabasePane() {
  const { ctx } = useSettings()
  return <DatabaseSection ctx={ctx} password={<PasswordRow />} upkeep={<Upkeep />} />
}

/** The image it runs, what renews it, and how it starts. */
function Upkeep() {
  const { ctx, config } = useSettings()
  const { running } = useImageUpdate(ctx)
  const admin = useIsProjectAdmin(ctx.projectId)
  const [changing, setChanging] = useState(false)
  // The version goes to the next line in one piece.
  const [, name = '', tag] = (config.source.image ?? '').match(/^(.*?)([:@][^/]*)?$/) ?? []
  return (
    <>
      <SettingRow
        id="source.image"
        title="Image"
        waiting={useWaiting(['source.image'])}
        value={
          <span className="font-mono text-caption [overflow-wrap:anywhere]">
            <Joints text={name} at={/(?<=\/)/} />
            <span className="inline-block">{tag}</span>
          </span>
        }
        menuLabel="More about the image"
        menu={
          (running || admin) && (
            <>
              {running && (
                <MenuItem icon={<Copy />} onSelect={() => void copyText(running, 'Digest')}>
                  Copy Digest
                </MenuItem>
              )}
              {admin && (
                <MenuItem icon={<Pencil />} onSelect={() => setChanging(true)}>
                  Use Another Image…
                </MenuItem>
              )}
            </>
          )
        }
      />
      <AnotherImage open={changing} onClose={() => setChanging(false)} />
      <NewerImageRow />
      <AutoUpdateRows />
      <Advanced
        rows={[
          // A database is made to start again whenever it stops: Always is its default.
          { id: 'deploy.restartPolicy', brings: ['deploy.maxRestarts'], set: (config.deploy.restartPolicy || 'always') !== 'always' || isSet(config, 'deploy.maxRestarts'), row: <RestartRows /> },
          // Servera writes this one, so it always has a value; it is an administrator's to change.
          { id: 'deploy.startCommand', set: false, row: <TextRow path="deploy.startCommand" placeholder="Automatic" mono long locked={!admin} /> },
        ]}
      />
    </>
  )
}

/** An image of someone's own: with other extensions, say. The next deploy sees whether it can open the data. */
function AnotherImage({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { ctx, config } = useSettings()
  const save = useSave()
  const engine = ctx.node.service.database?.engine
  return (
    <DialogRoot open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title="Use Another Image"
        description={`${engine === 'postgres' ? 'It has to be built on the official PostgreSQL image. ' : ''}${dataCheck(engine)}`}
      >
        <ImageForm now={config.source.image} submit="Use Image" onSave={(image) => save.mutateAsync((c) => withValue(c, 'source.image', image))} onDone={onClose} />
      </DialogContent>
    </DialogRoot>
  )
}
