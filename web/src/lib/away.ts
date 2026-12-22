import { errorMessage, isApiError } from './api'

/** Nobody answered, or only what stands in front of Servera did. */
export const isAway = (err: unknown) => isApiError(err) && [0, 502, 503, 504].includes(err.status)

/** The device has no network, and Servera does not run on it: that is why nobody answers. */
export const isOffline = () => navigator.onLine === false && !/(^|\.)localhost$|^127\.|^\[::1\]$/.test(location.hostname)

/** Why something could not be read, in one line. */
export const whyUnread = (err: unknown) => (!isAway(err) ? errorMessage(err) : isOffline() ? 'This device is offline' : 'Servera did not answer')
