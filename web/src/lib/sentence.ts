/**
 * The words the server's messages begin with when they do not begin with a name. A message that
 * begins with one of a service, a host or a field keeps it as it is written.
 */
const openers =
  /^(a|an|already|another|at|before|cannot|change|check|choose|connect|copy|could|enter|every|give|internal|invalid|it|its|name|no|not|nothing|one|only|paste|put|query|read|role|send|set|some|stop|that|the|there|these|this|token|too|turn|two-step|unknown|you|your)(?=[\s,:'’]|$)/

/** The server's message as a sentence on the screen: `the name is taken` begins with a capital, and `isn't` is written `isn’t` like the words around it. */
export function sentence(message: string): string {
  const text = message.replace(/(?<=\p{L})'(?=\p{L})/gu, '’')
  return openers.test(text) ? text[0].toUpperCase() + text.slice(1) : text
}
