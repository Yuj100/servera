// A dialog's title is written in Title Case, a question too (docs/design/experience.md, "Writing").
// This rule reads the words that stand in the code; a name that is put between them keeps its own.

const DIALOGS = new Set(['DialogContent', 'ConfirmDialog'])
const SMALL = new Set(['a', 'an', 'and', 'as', 'at', 'by', 'for', 'from', 'in', 'into', 'of', 'on', 'or', 'the', 'to', 'with'])

/** The first word that should begin with a capital. */
export function lowWord(text, opens = false) {
  let first = opens
  // Only what stands alone is a word: not a part of an address, nor what a name goes on with, as `’s`; and
  // `iPhone` is a name.
  for (const [word] of text.matchAll(/(?<![\p{L}\p{N}@./*’'-])\p{L}[\p{L}’'-]*/gu)) {
    if (/^[^\p{Lu}]+$/u.test(word) && (first || !SMALL.has(word))) return word
    first = false
  }
}

/** @type {import('eslint').Rule.RuleModule} */
export const titleCase = {
  meta: {
    type: 'problem',
    docs: { description: 'Write the titles of dialogs in Title Case' },
    messages: { low: 'A dialog’s title is in Title Case: “{{word}}” begins with a capital.' },
    schema: [],
  },
  create(context) {
    const read = (node, text, opens) => {
      const word = lowWord(text, opens)
      if (word) context.report({ node, messageId: 'low', data: { word } })
    }
    const visit = (node, opens) => {
      if (!node) return
      if (node.type === 'JSXExpressionContainer') visit(node.expression, opens)
      else if (node.type === 'Literal') typeof node.value === 'string' && read(node, node.value, opens)
      else if (node.type === 'JSXText') read(node, node.value, false)
      else if (node.type === 'TemplateLiteral') {
        node.quasis.forEach((q, i) => read(q, q.value.cooked, opens && i === 0 && q.value.cooked !== ''))
        node.expressions.forEach((e) => visit(e, false))
      } else if (node.type === 'ConditionalExpression') {
        visit(node.consequent, opens)
        visit(node.alternate, opens)
      } else if (node.type === 'LogicalExpression') visit(node.right, opens)
      else if (node.type === 'JSXElement' || node.type === 'JSXFragment') node.children.forEach((c) => visit(c, false))
    }
    return {
      JSXAttribute(node) {
        if (node.name.name === 'title' && DIALOGS.has(node.parent.name.name)) visit(node.value, true)
      },
    }
  },
}
