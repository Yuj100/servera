import { createCookieSessionStorage } from 'react-router'

export const storage = createCookieSessionStorage({ cookie: { name: 's', secrets: [process.env.SESSION_SECRET as string] } })
