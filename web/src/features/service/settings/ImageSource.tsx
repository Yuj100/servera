import { useQuery } from '@tanstack/react-query'
import { Copy, Unlink } from 'lucide-react'
import { useState } from 'react'
import { GitReposMark } from '@/components/GitProviderMark'
import { Group } from '@/components/Pane'
import { ServiceIcon } from '@/components/ServiceIcon'
import { MenuItem, MenuSeparator } from '@/components/ui/Menu'
import { copyText } from '@/lib/clipboard'
import { registriesQuery } from '@/lib/queries'
import { credentialFor } from '@/lib/registries'
import { useWorkspace } from '@/lib/workspace'
import { AutoUpdateRows } from './AutoUpdate'
import { checkImage } from './checks'
import { ConnectDialog, DisconnectDialog } from './ConnectSource'
import { FieldMenu, SettingRow, TextRow } from './fields'
import { NewerImageRow } from './ImageUpdate'
import { useImageUpdate } from './useImageUpdate'
import { useSettings } from './useSettings'

/** A service made from an image: which one, what pulls it, and how it stays up to date. */
export function ImageSource() {
  const { ctx, config } = useSettings()
  const { running } = useImageUpdate(ctx)
  const [asking, setAsking] = useState<'repo' | 'disconnect' | null>(null)
  const image = config.source.image ?? ''
  return (
    <Group>
      <TextRow
        path="source.image"
        mono
        icon={<ServiceIcon service={{ ...ctx.node.service, icon: '' }} source={config.source} size="xs" />}
        placeholder="ghcr.io/owner/app:latest"
        check={(text) => (text ? checkImage(text) : 'It needs an image to run.')}
        menu={
          <FieldMenu label="More about the image">
            {running && (
              <MenuItem icon={<Copy />} onSelect={() => void copyText(running, 'Digest')}>
                Copy Digest
              </MenuItem>
            )}
            <MenuItem icon={<GitReposMark />} onSelect={() => setAsking('repo')}>
              Use a Repository Instead…
            </MenuItem>
            <MenuSeparator />
            <MenuItem icon={<Unlink />} danger onSelect={() => setAsking('disconnect')}>
              Disconnect…
            </MenuItem>
          </FieldMenu>
        }
      />
      <NewerImageRow />
      <AutoUpdateRows />
      <CredentialsRow image={image} />
      <ConnectDialog kind={asking === 'repo' ? 'repo' : null} onClose={() => setAsking(null)} />
      <DisconnectDialog name="the image" open={asking === 'disconnect'} onOpenChange={(o) => !o && setAsking(null)} service={ctx.node.service.name} />
    </Group>
  )
}

/**
 * The registry credentials an image is pulled with, when the workspace has some for it (ADR 0050). A
 * public image says nothing; a private one without credentials says so in the deployment that fails.
 */
function CredentialsRow({ image }: { image: string }) {
  const { canEdit } = useSettings()
  const { current: workspace } = useWorkspace()
  const { data } = useQuery({ ...registriesQuery(workspace?.id ?? ''), enabled: canEdit && !!workspace && !!image, staleTime: 60_000 })
  const cred = data && credentialFor(data.registries, image)
  if (!cred) return null
  return <SettingRow id="credentials" title="Credentials" value={`${cred.username} at ${cred.registry}`} to={{ to: '/settings/$pane', params: { pane: 'sources' } }} />
}
