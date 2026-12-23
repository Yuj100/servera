import { ChevronDown } from 'lucide-react'
import { MenuChoice, MenuChoices, MenuContent, MenuRoot, MenuTrigger } from '@/components/ui/Menu'
import { REQUEST_METHODS, type RequestMethod } from '@/lib/cron'

/** How the URL in the field is called, at the field's end: most are only requested, and nobody is asked. */
export function MethodMenu({ value, onChange, onClosed }: { value: RequestMethod; onChange: (method: RequestMethod) => void; /** The focus goes on from here. */ onClosed: () => void }) {
  return (
    <MenuRoot>
      <MenuTrigger
        aria-label={`Method: ${value}`}
        className="-mr-2 flex h-9 shrink-0 animate-appear items-center gap-1.5 rounded-full px-3 text-body font-medium text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg data-[state=open]:bg-surface-2 data-[state=open]:text-fg pointer-coarse:h-11"
      >
        {value}
        <ChevronDown className="size-4 text-fg-subtle" aria-hidden />
      </MenuTrigger>
      <MenuContent
        className="min-w-36"
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          onClosed()
        }}
      >
        <MenuChoices value={value} onChange={onChange}>
          {REQUEST_METHODS.map((m) => (
            <MenuChoice key={m} value={m}>
              {m}
            </MenuChoice>
          ))}
        </MenuChoices>
      </MenuContent>
    </MenuRoot>
  )
}
