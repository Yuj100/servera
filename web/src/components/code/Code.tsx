import { Fragment, memo, type ReactNode } from 'react'
import { tokens, type Kind, type Lang, type Token } from '@/lib/syntax'

/** The colours of the code editor (lib/codemirror.ts), for code outside of it. */
const look: Record<Exclude<Kind, 'reference'>, string> = {
  key: 'text-[var(--syntax-type)]',
  string: 'text-[var(--syntax-string)]',
  number: 'text-[var(--syntax-number)]',
  literal: 'text-[var(--syntax-literal)]',
  comment: 'text-fg-subtle italic',
  punct: 'text-fg-subtle',
  variable: 'text-warning',
}

/** `${{SERVICE.NAME}}`: the braces step back. One that leads nowhere is underlined, as a mistake is. */
export function Reference({ text, broken, open = (t) => t }: { text: string; broken?: boolean; /** Draws the opening braces, for who marks a place in them. */ open?: (text: string) => ReactNode }) {
  const [, before, path, after] = /^(\$\{\{\s*)([^]*?)(\s*\}\})$/.exec(text)!
  return (
    <span className="text-fg-subtle">
      {open(before)}
      <span className={broken ? 'text-warning underline decoration-wavy decoration-1 underline-offset-2' : 'text-[var(--syntax-number)]'}>{path}</span>
      {after}
    </span>
  )
}

export function Part({ token: { text, kind }, children = text }: { token: Token; children?: ReactNode }) {
  if (!kind) return children
  if (kind === 'reference') return <Reference text={text} />
  return <span className={look[kind]}>{children}</span>
}

const Tokens = memo(function Tokens({ text, lang }: { text: string; lang: Lang }) {
  return tokens(text, lang).map((t, i) => <Part key={i} token={t} />)
})

/** The same, broken between its words only: a command goes on at a space, not after the hyphens of "--version". */
export function CodeWords({ lang, children }: { lang: Lang; children: string }) {
  const out: ReactNode[] = []
  let word: ReactNode[] = []
  const end = () => {
    if (word.length) out.push(<span key={out.length} className="inline-block max-w-full break-all">{word}</span>)
    word = []
  }
  for (const t of tokens(children, lang)) {
    for (const text of t.text.split(/(\s+)/)) {
      if (text.trim()) word.push(<Part key={word.length} token={t}>{text}</Part>)
      else if (text) {
        end()
        out.push(text)
      }
    }
  }
  end()
  return out
}

/** Languages whose lines are read one by one: of a long text only the lines that changed are read again. */
const byLine = new Set<Lang>(['yaml', 'headers', 'markdown'])

/** Code in its colours. The text is never changed, so it lies exactly under a field's own. */
export function Code({ lang, children }: { lang: Lang; children: string }) {
  if (!byLine.has(lang)) return <Tokens text={children} lang={lang} />
  return children.split('\n').map((line, i) => (
    <Fragment key={i}>
      {i > 0 && '\n'}
      <Tokens text={line} lang={lang} />
    </Fragment>
  ))
}
