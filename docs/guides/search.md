# Search

Press ⌘K (Ctrl+K on Windows and Linux) anywhere in the dashboard, or the magnifying glass in the bar.
One field finds everything you can open, and does what you can do.

| Type | You get |
|---|---|
| `storefront`, `postgres` | the project, service, volume, server or extension of that name |
| `api logs`, `postgres password` | one place or setting of one thing: name both |
| `2fa`, `dockerfile`, `memory`, `webhook` | the setting, by the word you know it by |
| `restart`, `stop api`, `deploy` | what can be done; what takes something away asks first |
| `staging` | the environment, and you stay in the same place |
| `add`, `new environment`, `dark`, `sign out` | the rest of what the dashboard can do |

- The first row is ready: Enter takes it. ↑ and ↓ move, and ⌘Enter (Ctrl+Enter) opens the row in a new
  tab while Search stays.
- What is open comes before what is elsewhere, so in a service `memory` means that service's memory.
- `restart` alone may mean several services. Then no row is ready, and the first Enter only picks one.
- A small typing mistake is forgiven when nothing else fits.
- Before you type, it lists what you opened last and what can be done where you are. What you opened
  is remembered in this browser only.

You find what you may open. Somebody who only looks around is not offered deploys or variables, and the
installation's settings are its administrators'.

Press ? for the other keys.
