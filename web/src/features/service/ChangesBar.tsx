import { Rocket, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { InfoTip } from '@/components/ui/InfoTip'
import type { PendingChanges } from '@/lib/pending'
import { useDiscardChanges, useServiceChanges } from '@/lib/queries'
import type { ServiceChanges, VariableChange } from '@/lib/types'
import { changesPill } from '../project/changesPill'
import { ReviewChangesDialog } from '../project/ReviewChangesDialog'

const sectionNames: Record<ServiceChanges['settings'][number], string> = {
  source: 'Source',
  build: 'Build',
  deploy: 'Deploy',
  networking: 'Networking',
  database: 'Extensions loaded at start',
  backup: 'Point-in-time recovery',
}

const changeWords: Record<VariableChange['change'], string> = { added: 'added', edited: 'edited', removed: 'removed' }

/**
 * Saved, not deployed (experience.md, "Change"): what changed, by name, with the ways out: review
 * it change by change (ADR 0056), deploy it, or discard it and go back to what is running.
 */
export function ChangesBar({
  projectId,
  environmentId,
  serviceId,
  serviceName,
  pending,
  deploying,
  onDeploy,
  onDeployed,
  onDiscarded,
}: {
  projectId: string
  environmentId: string
  serviceId: string
  serviceName: string
  pending: PendingChanges
  deploying: boolean
  onDeploy: () => void
  onDeployed: () => void
  onDiscarded: () => void
}) {
  const changes = useServiceChanges(serviceId, environmentId, true)
  const discard = useDiscardChanges(projectId, environmentId)
  const [confirm, setConfirm] = useState(false)
  const [review, setReview] = useState(false)
  const c = changes.data
  const own = c?.variables ?? []
  const shared = c?.shared ?? []
  const settings = c?.settings ?? []
  const restorableVars = own.length > 0 && !!c?.variablesRestorable
  const canDiscard = settings.length > 0 || restorableVars

  const items = [
    ...own.map((v) => ({ key: `v:${v.key}`, mono: v.key, text: changeWords[v.change] })),
    ...settings.map((s) => ({ key: `s:${s}`, mono: '', text: `${sectionNames[s]} settings` })),
    ...shared.map((v) => ({ key: `sh:${v.key}`, mono: v.key, text: `shared, ${changeWords[v.change]}` })),
  ]

  return (
    // The canvas's change bar in the panel (experience.md, "Change"): the panel's surface, blue only for
    // the state (the dot) and the way out (Deploy).
    <div role="status" className={changesPill}>
      <span className="size-2 shrink-0 rounded-full bg-change" aria-hidden />
      <button
        type="button"
        onClick={() => setReview(true)}
        disabled={items.length === 0}
        aria-label="Review changes"
        className="-my-1 -ml-2 flex min-w-0 flex-1 items-baseline gap-1.5 overflow-hidden rounded-control py-1 pl-2 text-left whitespace-nowrap transition-colors enabled:hover:bg-surface-3/60"
      >
        <span className="shrink-0 font-semibold text-fg">{pending.label || 'Changes saved'}</span>
        {items.length > 0 && (
          <span className="truncate text-fg-muted" aria-label="Changes">
            ·{' '}
            {items.slice(0, 3).map((i, n) => (
              <span key={i.key}>
                {n > 0 && ', '}
                {i.mono && <span className="font-mono text-fg">{i.mono}</span>} {i.text}
              </span>
            ))}
            {items.length > 3 && ` +${items.length - 3}`}
          </span>
        )}
      </button>
      {own.length > 0 && c && !c.variablesRestorable && (
        <InfoTip>
          These variable edits were made before Servera kept a copy of the running deployment&apos;s variables, so they
          cannot be discarded. Change them back by hand, or deploy.
        </InfoTip>
      )}
      <span className="flex shrink-0 items-center gap-1">
        {canDiscard && (
          <button
            type="button"
            onClick={() => setConfirm(true)}
            className="inline-flex h-8 items-center gap-1.5 rounded-control px-3 text-body font-medium text-fg-muted transition-colors hover:bg-surface-3/60 hover:text-fg"
          >
            <Undo2 className="size-3.5" />
            Discard
          </button>
        )}
        <button
          type="button"
          onClick={onDeploy}
          disabled={deploying}
          className="inline-flex h-8 items-center gap-1.5 rounded-control bg-change px-3.5 text-body font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-60"
        >
          <Rocket className="size-3.5" />
          Deploy
        </button>
      </span>

      <ReviewChangesDialog
        open={review}
        onOpenChange={setReview}
        projectId={projectId}
        environmentId={environmentId}
        serviceId={serviceId}
        onDeployed={onDeployed}
      />
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={`Discard changes to ${serviceName}?`}
        description="The service goes back to the variables and settings of its running deployment. Nothing is redeployed."
        confirmLabel="Discard Changes"
        danger
        loading={discard.isPending}
        onConfirm={() =>
          discard.mutate(serviceId, {
            onSuccess: () => {
              setConfirm(false)
              toast.success('Changes discarded')
              onDiscarded()
            },
          })
        }
      >
        <ul className="flex flex-col divide-y divide-border rounded-card bg-surface-2/60 px-3.5 text-left text-body [&>li]:py-2">
          {restorableVars &&
            own.map((v) => (
              <li key={v.key} className="flex justify-between gap-3">
                <span className="truncate font-mono text-caption">{v.key}</span>
                <span className="text-fg-muted">{v.change === 'added' ? 'removed' : 'restored'}</span>
              </li>
            ))}
          {settings.map((s) => (
            <li key={s} className="flex justify-between gap-3">
              <span>{sectionNames[s]} settings</span>
              <span className="text-fg-muted">restored</span>
            </li>
          ))}
        </ul>
        {(shared.length > 0 || (own.length > 0 && !restorableVars)) && (
          <p className="mt-3 text-left text-caption leading-relaxed text-fg-muted">
            {own.length > 0 && !restorableVars &&
              'Variable edits made before this deployment kept a copy of its variables cannot be discarded; change them back by hand. '}
            {shared.length > 0 && 'Shared variables are not touched here: they belong to every service. Change them in Shared Variables.'}
          </p>
        )}
      </ConfirmDialog>
    </div>
  )
}
