export type Security = 'starttls' | 'tls' | 'none'

/** How a mail server is encrypted on a port, as is the custom: from the start on 465, once asked on the others. */
export const securityFor = (port: string): Security => (port.trim() === '465' ? 'tls' : 'starttls')
