import { SourceLogo } from '@/components/SourceLogo'
import { PickList, Tick } from '@/components/ui/PickList'
import type { GitHubAccount } from '@/lib/githubAccounts'

/** The accounts repositories come from, each to be ticked: which ones a workspace may use. */
export function GitHubAccountChecklist({
  accounts,
  isOn,
  onToggle,
  disabled,
}: {
  accounts: GitHubAccount[]
  isOn: (id: string) => boolean
  onToggle: (id: string) => void
  disabled?: boolean
}) {
  return (
    <PickList label="Accounts">
      {accounts.map((a) => (
        <Tick key={a.id} mark={<SourceLogo kind={a.logo} />} title={a.label} value={a.detail} on={isOn(a.id)} disabled={disabled} onChange={() => onToggle(a.id)} />
      ))}
    </PickList>
  )
}
