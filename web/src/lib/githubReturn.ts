import { useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect } from 'react'
import { toast } from 'sonner'

/** Says once how a trip through GitHub went (?github=installed|error|invalid-state), then clears the address. */
export function useGitHubReturn() {
  const navigate = useNavigate()
  const { github: result } = useSearch({ strict: false })
  useEffect(() => {
    if (!result) return
    if (result === 'installed') toast.success('GitHub is connected')
    else if (result === 'error') toast.error('GitHub did not finish connecting. Try again.')
    else if (result === 'invalid-state') toast.error('That link from GitHub has expired. Start again here.')
    void navigate({ to: '.', search: (prev) => ({ ...prev, github: undefined }), replace: true })
  }, [result, navigate])
}
