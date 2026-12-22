# 0102. Three places, one Add, and settings by intent

- **Status:** Accepted; the window around the places is changed by [ADR 0103](0103-coming-closer.md)
- **Date:** 2026-12-22

## Context

The dashboard grew one good feature at a time, and each brought its own page. Going through it page by
page, asking of each button and place why it is there, showed four things.

- **The same act had several shapes.** Something new could start on `/new`, in a project's Add menu, on
  `/import/compose`, in `/welcome` or by dropping a folder. Each lacked something another had.
- **Our words, not the person's.** "Architecture" and "Observability" are what builders call things.
  The rail showed them as icons without words.
- **Thirteen panes of settings and seven of a project's**, sorted by how the code is divided. A second
  step for signing in, tokens and sessions stood in three places.
- **Setting up came before using.** Six optional steps stood between creating the account and the first
  thing online, and the project was the last of them.

Someone who has never run a server should be able to use Servera without a guide, and someone who runs
fifty services should miss nothing.

## Decision

**Three places outside a project, four inside, one way to add, and settings grouped by what a person
wants to do.** The three apps use the same places, in the same order, with the same words.

| Place | Holds |
|---|---|
| Home | **Projects · Servers · Settings** |
| Project | **Services · Logs · Health · Settings** |
| App | **Overview · Deployments · Logs · Variables · Settings** (a function also has **Code**) |
| Database | **Overview · Data · Backups · Logs · Settings** |
| Settings | **You · Notifications · Backups · Domains · Sources · People · Updates** |
| Project settings | **General · Variables · Environments · Access · Webhooks** |

- **The state control** ([ADR 0101](0101-one-state-one-list.md)) stands at the end of the bar on every
  page. It takes the place of the bell, the amber triangle, the dots on tabs, the failing chip, the
  setup checklist and the update and off-site notices.
- **One Add.** The same list, in the same words and order, whether it starts a project or joins one. A
  Compose file, a folder and an import are things you can add, not pages.
- **The first screen is Add.** `/welcome` is gone. What it asked for (a copy of the backups elsewhere, a
  channel for notifications, the recovery kit) are rows of the one list, each when it matters. Creating
  the account asks for a name, an email address and a password.
- **Agents and Tokens** is one page under Settings → You. Connecting one happens once; it is offered again in Add and on a
  failure.
- **Terminal** is something you do, not a place: it opens from a service's menu and from ⌘K.
- **Health draws itself.** A project shows its charts from the first day; arranging them is optional.
- **Deploy is the main button.** A change offers **Discard · Save for Later · Deploy**. Saving without
  deploying is the exception and has a name that says so.
- **What appears later, by fixed rules.** The environment picker comes with a second environment, the
  workspace switcher with a second workspace, search and sorting on Projects from nine projects. With one
  server, Servers opens that server. Nothing appears or moves by guessing.
- **Advanced is folded, and never hides a change.** A setting most people leave alone is folded under
  Advanced; one that differs from its default always shows. ⌘K finds every page and setting, folded or
  not.

Addresses follow the words: `/servers`, `/settings/<pane>`, `/projects/<id>/health`,
`/projects/<id>/settings/<pane>`. The old ones redirect. The API keeps its names.

## Alternatives considered

- **Keep the pages and add search.** Search helps who knows the word. It does not help the person who
  does not know that a thing exists.
- **A simple and an expert mode.** Two products to keep right, and nobody knows which one they are in.
  Folding by a fixed rule gives the same calm without a switch.
- **"Deploys" for Deployments.** Shorter, but the API, the CLI and Railway's users say deployments. The
  verb is Deploy.

## Consequences

- The dashboard, the Mac app, the iPhone app, the CLI's help and the guides change in one release. Two
  sets of words at once would be worse than either.
- An older app works with a newer server: words come from the app, states from the API.
- Every screenshot and every guide that names a place has to be gone through.
- Something new must first show which place it belongs to and what it takes away
  ([experience.md](../design/experience.md#less-in-rules)).
