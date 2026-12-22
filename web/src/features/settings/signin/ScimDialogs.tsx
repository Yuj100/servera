import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { CopyField } from '@/components/ui/CopyField'
import { DialogContent, DialogFooter, DialogRoot } from '@/components/ui/Dialog'
import { Field } from '@/components/ui/Input'
import type { useScim } from './useScim'

/** The questions about a provider's SCIM, and what it is given. */
export function ScimDialogs({ asking, made, change }: ReturnType<typeof useScim>) {
  const about = asking.item
  const given = made.item
  const off = about?.ask === 'off'
  return (
    <>
      <ConfirmDialog
        open={asking.open}
        onOpenChange={(o) => !o && asking.close()}
        title={off ? `Turn Off SCIM for ${about.provider.name}?` : `New SCIM Token for ${about?.provider.name}?`}
        description={off ? 'Its token stops working. Accounts and their workspaces stay as they are.' : 'The one it has stops working.'}
        confirmLabel={off ? 'Turn Off' : 'Make New Token'}
        danger={off}
        loading={change.isPending}
        onConfirm={() => about && change.mutate({ provider: about.provider, on: !off })}
      />
      {/* What is shown once is not closed by a click beside it. */}
      <DialogRoot open={made.open}>
        {given && (
          <DialogContent title={`SCIM for ${given.name}`} description={`Give both to ${given.name}. It then adds people here, and shuts them out when they leave. The token is not shown again.`} hideClose>
            <div className="flex flex-col gap-5">
              <Field label="Base URL" htmlFor="scim-url">
                <CopyField id="scim-url" value={given.url} label="Copy base URL" />
              </Field>
              <Field label="Token" htmlFor="scim-token">
                <CopyField id="scim-token" value={given.token} label="Copy token" />
              </Field>
            </div>
            <DialogFooter>
              <Button variant="primary" onClick={made.close}>
                Done
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </DialogRoot>
    </>
  )
}
