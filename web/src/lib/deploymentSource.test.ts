import { describe, expect, it } from 'vitest'
import { repoFolder } from './deploymentSource'

describe('repoFolder', () => {
  it('leads to the folder at its commit', () => {
    expect(repoFolder('acme/functions', 'functions/hello', 'a1b2c3d')).toEqual({ label: 'acme/functions/functions/hello', url: 'https://github.com/acme/functions/tree/a1b2c3d/functions/hello' })
    expect(repoFolder('https://github.com/acme/functions.git', '/', 'main')).toEqual({ label: 'acme/functions', url: 'https://github.com/acme/functions/tree/main' })
    expect(repoFolder('https://gitlab.com/acme/functions.git', 'hello', 'a1b2c3d').url).toBe('https://gitlab.com/acme/functions/-/tree/a1b2c3d/hello')
  })
  it('leads to the repository before anything was fetched, and nowhere when the server is not known', () => {
    expect(repoFolder('acme/functions', 'hello', undefined).url).toBe('https://github.com/acme/functions')
    expect(repoFolder('https://code.acme.dev/team/functions.git', 'hello', 'a1b2c3d').url).toBe('')
  })
})
