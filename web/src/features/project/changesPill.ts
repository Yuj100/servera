/**
/**
 * Saved, not live yet (experience.md, "Change"): one pill at the foot of the window, in the same
 * place on the map and in a service. On a phone it stands over the places. Of two only the one marked
 * data-first shows: its deploy takes along what the other is about.
 */
export const changesPill =
  'changes-pill [body:has([data-first])_&:not([data-first])]:hidden ' +
  'pointer-events-auto absolute bottom-6 left-1/2 z-20 flex max-w-[calc(100%-24px)] -translate-x-1/2 items-center gap-1 rounded-full bg-material py-1.5 pr-1.5 pl-5 ' +
  'text-body shadow-float backdrop-blur-xl backdrop-saturate-150 animate-rise max-md:bottom-[calc(72px+env(safe-area-inset-bottom))]'
