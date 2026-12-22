// Numbers, sizes, times and dates are written in one way everywhere (docs/design/experience.md,
// "Numbers and times"), by the functions of src/lib/format.ts, which are tested against the words
// the server, the command line and the apps share. This rule reports a file that writes its own.

const OWN = new Set(['toFixed', 'toPrecision', 'toLocaleString', 'toLocaleDateString', 'toLocaleTimeString'])

/** @type {import('eslint').Rule.RuleModule} */
export const noOwnFormat = {
  meta: {
    type: 'problem',
    docs: { description: 'Write numbers and times with src/lib/format.ts' },
    messages: { own: '{{name}}(): use a function of @/lib/format (count, short, bytes, percent, latency, duration, relativeTime…) instead.' },
    schema: [],
  },
  create(context) {
    if (/[\\/]lib[\\/]format(\.test)?\.ts$/.test(context.filename)) return {}
    return {
      'CallExpression > MemberExpression.callee'(node) {
        const name = node.property.type === 'Identifier' && !node.computed ? node.property.name : ''
        if (OWN.has(name)) context.report({ node, messageId: 'own', data: { name } })
      },
    }
  },
}
