import { queryOptions } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { keys } from '@/lib/queries'

/** What an extension asks for. It is not read again by itself: what somebody reads must not change under their eyes. */
export const previewQuery = (of: { source: string } | { extension: string }) =>
  queryOptions({ queryKey: keys.extensionPreview(of), queryFn: () => api.previewExtension(of), staleTime: Infinity, retry: false })
