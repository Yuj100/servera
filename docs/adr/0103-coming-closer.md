# 0103. One bar at every distance, and coming closer instead of a panel

- **Status:** Accepted
- **Date:** 2026-12-22
- **Changes:** [ADR 0102](0102-three-places.md) (the rail, the tab bars, where Agents stands)

## Context

ADR 0102 settled which places there are and what they are called. The window around them still had
three shapes. Home had a bar with underlined tabs under it. A project had a grey bar, a rail of icons
and a framed area. A service had a panel over the map with a head and a row of tabs of its own. Each
was fine alone; together they were three programs, with four kinds of navigation on screen at once
(the bar, the rail, the tabs, the sections of Settings).

The panel cost the most. It kept the map in view, but the map moved, shrank and turned grey each time,
and nobody read it. The panel was too narrow for data, for logs and for variables, so it grew for some
tabs. Deployments and the terminal opened over it, a third layer. On a phone it covered everything
anyway, and the Mac and the iPhone each had solved the same thing in their own way.

## Decision

**The window shows one thing at a time, whole, and one bar leads everywhere.**

- **Three distances**: everything you have, a project, a service. Pressing a card makes it grow until it
  is the page; going back shrinks it to its place. A deployment and a terminal are one step closer.
- **One bar at every distance**: the path of names on the left, the places of what is open in the
  middle, and Search, Add, the state and the account on the right. It has no ground and no line. On a
  phone the places float at the foot of the window.
- **The rail, the underlined tabs, the frame, the panel and the chips of sections are gone.**
- **All settings have one form**: a list of words and a pane, for the installation, a project and a
  service.
  *Amended 2026-12-22:* a service's settings are one page of parts under their names. Six panes for some
  twenty rows made people guess which word held the port; the addresses of the panes lead to the parts.
- **One ground, one kind of box.** Pages are white or black, and what belongs together stands in a
  grey pane without a line around it.
- **Agents and Tokens** is one page under You, since an agent is a token with a name.
- **The three apps have the same frame.** The Mac's toolbar is this bar; the iPhone's navigation bar and
  tab bar are its two halves, and its zoom transition is the same step closer.

Addresses do not change. A service is still `?service=` on its project's page, so the map stays
mounted under it and a link opens at any distance. Opening is a step in the browser's history; moving
between places is not.

## Alternatives considered

- **Keep the panel and make it wider.** It was at 58 % of the window and 74 % for data. What was left of
  the map could not be used.
- **A route of its own for a service.** The map would be built again on every step back, and the card
  would have no place to return to.
- **A sidebar with everything in it**, as many tools have. It says at all times what else could be
  done, which is the opposite of one thing on screen; and it does not fit a phone.

## Consequences

- Comparing two services side by side takes two windows. The map, Health and Logs show several at once.
- The map no longer follows the chosen service. Its place is kept, so coming back is where one left.
- Every screenshot in the guides changes again; they were changing for ADR 0102 anyway.
- The Mac app gives up its sidebar.
