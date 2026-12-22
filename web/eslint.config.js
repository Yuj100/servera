import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import globals from 'globals'
import tseslint from 'typescript-eslint'
import { noArbitrarySize } from './eslint/noArbitrarySize.js'
import { noInlineQueryKey } from './eslint/noInlineQueryKey.js'
import { noOwnFormat } from './eslint/noOwnFormat.js'
import { titleCase } from './eslint/titleCase.js'

export default tseslint.config(
  { ignores: ['dist', 'node_modules'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { ecmaVersion: 2023, globals: globals.browser },
    plugins: {
      'react-hooks': reactHooks,
      'react-refresh': reactRefresh,
      servera: { rules: { 'no-inline-query-key': noInlineQueryKey, 'no-arbitrary-size': noArbitrarySize, 'no-own-format': noOwnFormat, 'title-case': titleCase } },
    },
    rules: {
      ...reactHooks.configs.recommended.rules,
      'react-refresh/only-export-components': ['warn', { allowConstantExport: true }],
      '@typescript-eslint/no-explicit-any': 'error',
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
      'servera/no-inline-query-key': 'error',
      'servera/no-arbitrary-size': 'error',
      'servera/no-own-format': 'error',
      'servera/title-case': 'error',
      // Asked again, a query without an answer is no longer failed: the page would blink between its error and its waiting shape.
      'no-restricted-syntax': [
        'error',
        {
          selector: "LogicalExpression[operator='&&'][left.property.name='isError'][right.operator='!'], LogicalExpression[operator='&&'][left.name='error'][right.operator='!'][right.argument.name='data']",
          message: 'Use useFailure (lib/useFailure.ts): it keeps the error while the query is asked again.',
        },
      ],
    },
  },
)
