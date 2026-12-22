import { useState } from 'react'
import { SourceLogo, type SourceLogoKind } from '@/components/SourceLogo'
import { DialogContent, DialogRoot } from '@/components/ui/Dialog'
import { DialogStep } from '@/components/ui/DialogStep'
import { Pick, PickList } from '@/components/ui/PickList'
import type { GitHubStatus, RegistryCredential, Workspace } from '@/lib/types'
import { isPrivate } from './github'
import { GitHubForm, GitHubInstall } from './GitHubForm'
import { RegistryForm } from './RegistryForm'
import { ServerForm, type ServerKind } from './ServerForm'

const SERVERS: Array<{ kind: ServerKind; title: string }> = [
  { kind: 'gitlab', title: 'GitLab' },
  { kind: 'gitea', title: 'Gitea' },
  { kind: 'forgejo', title: 'Forgejo' },
]
const REGISTRIES: Array<{ host: string; logo: SourceLogoKind; title: string }> = [
  { host: 'docker.io', logo: 'docker', title: 'Docker Hub' },
  { host: 'ghcr.io', logo: 'github', title: 'GitHub Container Registry' },
  { host: 'registry.gitlab.com', logo: 'gitlab', title: 'GitLab Container Registry' },
  { host: '', logo: 'registry', title: 'Another Registry' },
]

type Step = { at: 'pick' } | { at: 'github' } | { at: 'server'; kind: ServerKind; title: string } | { at: 'registry'; host: string; title: string }

/**
 * One way to add where code or images come from: which it is, then only what that one needs. GitHub
 * is asked on GitHub's own pages, and the browser comes back to the list with the new account.
 */
export function AddSource({
  open,
  onOpenChange,
  github,
  workspace,
  registries,
  manyWorkspaces,
  installing,
  onInstall,
  onAdded,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** What GitHub is to this installation; without it (not an administrator) only registries are asked. */
  github?: GitHubStatus
  /** Whose registries: they belong to a workspace. Without it, none can be added. */
  workspace?: Workspace
  registries: RegistryCredential[]
  manyWorkspaces: boolean
  /** Leaves for GitHub, to choose another account for the app there is. */
  installing: boolean
  onInstall: () => void
  onAdded: (id: string) => void
}) {
  const [step, setStep] = useState<Step>({ at: 'pick' })
  const back = () => setStep({ at: 'pick' })
  const added = (id: string) => {
    onOpenChange(false)
    onAdded(id)
  }
  const head: { title: string; description?: string } =
    step.at === 'pick'
      ? { title: github ? 'Add a source' : 'Add a registry' }
      : step.at === 'github'
        ? !github?.configured
          ? { title: 'Connect GitHub', description: 'GitHub makes an app of your own for Servera, then asks which repositories it may read.' }
          : isPrivate(github)
            ? { title: 'Let other accounts use the app', description: `GitHub installs ${github.app?.name} on ${github.app?.owner} only, while it is private. Choose Make public there, then come back.` }
            : { title: 'Add a GitHub account', description: 'The app is public now. GitHub asks which account, and which of its repositories Servera may read.' }
        : { title: `Connect ${step.title === 'Another Registry' ? 'a registry' : step.title}`, description: step.at === 'registry' && manyWorkspaces ? `For the services of ${workspace?.name}.` : undefined }

  return (
    <DialogRoot open={open} onOpenChange={onOpenChange}>
      <DialogContent title={head.title} description={head.description}>
        <DialogStep step={step.at === 'server' ? step.kind : step.at === 'registry' ? `registry ${step.host}` : step.at}>
          {step.at === 'pick' ? (
            <div className="-mb-2 flex flex-col gap-4">
              {github && (
                <PickList label="Repositories" heading={!!workspace}>
                  <Pick
                    mark={<SourceLogo kind="github" />}
                    title={github.configured ? 'Another GitHub Account' : 'GitHub'}
                    loading={installing}
                    onPress={() => (github.configured && !isPrivate(github) ? onInstall() : setStep({ at: 'github' }))}
                  />
                  {SERVERS.map((s) => (
                    <Pick key={s.kind} mark={<SourceLogo kind={s.kind} />} title={s.title} onPress={() => setStep({ at: 'server', ...s })} />
                  ))}
                </PickList>
              )}
              {workspace && (
                <PickList label="Container images" heading={!!github}>
                  {REGISTRIES.map((r) => (
                    <Pick key={r.title} mark={<SourceLogo kind={r.logo} />} title={r.title} onPress={() => setStep({ at: 'registry', host: r.host, title: r.title })} />
                  ))}
                </PickList>
              )}
            </div>
          ) : step.at === 'github' ? (
            github && (github.configured ? <GitHubInstall status={github} installing={installing} onInstall={onInstall} onBack={back} /> : <GitHubForm status={github} onBack={back} />)
          ) : step.at === 'server' ? (
            <ServerForm kind={step.kind} onBack={back} onAdded={(c) => added(`git-${c.id}`)} />
          ) : (
            workspace && <RegistryForm workspace={workspace} host={step.host} registries={registries} backLabel="Back" onBack={back} onSaved={(id) => added(`registry-${id}`)} />
          )}
        </DialogStep>
      </DialogContent>
    </DialogRoot>
  )
}
