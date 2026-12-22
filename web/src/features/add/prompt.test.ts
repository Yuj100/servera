import { expect, it } from 'vitest'
import { agentPrompt } from './prompt'

const at = 'https://servera.example.com'

it('asks for what was wished', () => {
  const prompt = agentPrompt(' a page that counts days ', at)
  expect(prompt).toContain(`deploy it on Servera (${at}): a page that counts days\n`)
  expect(prompt).toContain('Write the code, then with the servera tools create a project')
  expect(prompt).toContain(`curl -fsSL ${at}/cli/install.sh | sh`)
})

it('is for the code at hand when nothing was wished', () => {
  expect(agentPrompt('', at)).toContain('deploy this directory')
  expect(agentPrompt('', at, 'Storefront')).toContain('open the project "Storefront"')
})
