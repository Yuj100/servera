import { RuleTester } from 'eslint'
import tseslint from 'typescript-eslint'
import { describe, it } from 'vitest'
import { noOwnFormat } from './noOwnFormat.js'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

const tester = new RuleTester({ languageOptions: { parser: tseslint.parser } })
const own = [{ messageId: 'own' }]

tester.run('no-own-format', noOwnFormat, {
  valid: ['bytes(v)', 'const n = Math.round(v * 10) / 10', { code: 'n.toLocaleString("en-GB")', filename: 'src/lib/format.ts' }],
  invalid: [
    { code: 'const t = `${v.toFixed(1)}%`', errors: own, filename: 'src/features/a.ts' },
    { code: 'n.toLocaleString()', errors: own, filename: 'src/features/a.ts' },
    { code: 'new Date(at).toLocaleDateString("en-US")', errors: own, filename: 'src/features/a.ts' },
  ],
})
