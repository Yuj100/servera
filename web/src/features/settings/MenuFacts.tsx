import * as DM from '@radix-ui/react-dropdown-menu'

/** What a row's menu says before what it does: facts one looks up now and then, a line each. */
export function MenuFacts({ children }: { children: Array<string | false | null | undefined> }) {
  return (
    <>
      <DM.Label className="flex max-w-72 flex-col gap-0.5 px-2.5 pt-2 pb-1.5 text-caption text-fg-muted">
        {children.filter(Boolean).map((line) => (
          <span key={String(line)} className="[overflow-wrap:anywhere]">
            {line}
          </span>
        ))}
      </DM.Label>
      <DM.Separator className="mx-2 my-1 h-px bg-border" />
    </>
  )
}
