import { mkdirSync, writeFileSync } from 'node:fs'

mkdirSync('dist', { recursive: true })
writeFileSync('dist/index.js', "export const hello = (who) => `Hello from ${who}`\n")
