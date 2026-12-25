import type { LinkProps } from '@tanstack/react-router'
import { FIRST_PAGE } from '@/lib/extensions'
import type { Way } from './screen'

/** A page of an extension, in this dashboard. */
export const pageLink = (extensionId: string, page: string): LinkProps =>
  (page === FIRST_PAGE
    ? { to: '/settings/extensions/$extensionId', params: { extensionId } }
    : { to: '/settings/extensions/$extensionId/$page', params: { extensionId, page } }) as LinkProps

/** Where something inside Servera is. */
export function wayLink(extensionId: string, way: Exclude<Way, { to: 'link' }>): LinkProps {
  if (way.to === 'page') return pageLink(extensionId, way.page)
  const { projectId, environmentId: env, serviceId: service, deploymentId: deployment } = way
  return { to: '/projects/$projectId', params: { projectId }, search: { env, service, ...(deployment && { tab: 'deployments', deployment }) } } as LinkProps
}
