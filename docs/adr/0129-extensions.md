# 0129. Extensions: apps with few rights, and screens that Servera draws

- **Status:** Accepted
- **Date:** 2026-12-25
- **Builds on:** [0038 Compose import](0038-docker-compose-import.md), [0101 One state, one list](0101-one-state-one-list.md), [0108 Ask first](0108-ask-first.md), and the plan by [@omersrnone](https://github.com/omersrnone) in [#253](https://github.com/servera-build/servera/issues/253)

## Context

Some things people want from Servera do not belong in its core: they are for one provider, cost money, or
matter to a few. They cannot be built beside it either. A token is too weak or far too strong, nobody sees
what such an app may do, nothing cleans up after it, and it has nowhere to show anything.

#253 planned the general part: an extension is an ordinary app, an ability is a permission, and what it adds
is marked as its own. It left screens out. But an extension whose page is a website of its own is not there on
a phone, looks like something else, and asks people to sign in again. Servera has a dashboard, an iPhone and a
Mac app and an Android app, and a Windows app is on its way.

## Decision

**An extension is an app that calls Servera, with the few permissions a person agreed to. It says what its
pages contain; Servera draws them.**

### What it is

1. **One container, from a Compose file** with `x-servera.extension`: the version of the API it needs
   (`contract`), of the vocabulary (`level`), its own `version`, one sentence `about`, `permissions`, the hosts it
   may link to (`links`), the port that wants a public address (`public`) and labels for its settings. The settings
   are the file's `${VARIABLES}`. The part is read strictly: an unknown key refuses it. Also refused are `build`,
   `ports`, a second service, directories of the host, `privileged`, and variables named `SERVERA_*`.
2. **It only calls out.** Servera never calls it, and no page waits for it. It asks `POST /next` with the place it
   had reached and waits there for up to 50 seconds; the answer says what changed and which buttons were pressed.
   That call is also its sign of life. An unknown place is answered with everything it may hear, which is the
   whole rule for recovery: **the list is the truth, an event only says "look again"**.
3. **Its token is of a kind of its own**, one for each deployment, and ends with it. It opens the routes for
   extensions that its permissions name, and is refused everywhere else.

### Screens

4. **Pages are data.** An extension sends a page when it changes; Servera checks and stores it, and every app
   reads the stored one. A page is a state, at most one main button, and blocks of four kinds: `rows`, `figures`,
   `chart` and `log`. Rows lead to other pages, to a service, a deployment or a link. A button may ask with a form
   first.
5. **It says what a thing means, never how it looks.** Refused for good are HTML, Markdown, colours, sizes, columns,
   things within things, banners, images from elsewhere, dialogs that open by themselves and a place in the bar.
   What does not fit is a link to the extension's own address. A field for a secret does not exist: secrets
   are typed into Servera's own form at installing.
6. **Servera writes the words that matter.** Whose page it is and whether it was reviewed stand on it and in every
   dialog. A state is one of `fine`, `working`, `waiting`, `broken` and `off`, drawn as everywhere. Numbers come with
   their kind, and Servera writes them out once for all apps.
7. **Old apps keep working.** The vocabulary only grows. An app says which level it can draw, and a block that is
   newer comes with a function in Servera that says the same in older ones. Authors write no second version.
   Shared examples, with an outline of what has to be on the screen, are tests in every app.
8. **A press is an order, not a right.** It is taken from a person's session or paired app, never from an API
   token; from an administrator; only for what the page showed them, word for word; and once. It is handed to the
   extension once and never repeated by itself: it may have cost money. If nobody took it for 30 seconds, it is
   withdrawn and the page says that nothing was done. If it was taken and nothing was heard, the page says that.

### Permissions

9. **Each is one name, one sentence that Servera writes, its routes and its limits.** They hold for the projects
   that a person chose; none is chosen beforehand, and any other project does not exist for the extension. A
   permission is never widened: more is a new name.

   | Permission | What it allows |
   | --- | --- |
   | `services` | See the services of those projects: names, addresses, whether they run, and their deployments |
   | `logs` | Read their logs. The values of their secrets are replaced by the names, as for the first visitor |
   | `needs` | Put lines into "What needs you" and notify administrators: 3 at a time, 5 notifications a day |
   | `own-variables` | Add variables of its own to services, and read, change or remove no others |
   | `build-servers` | Add build servers for those projects, see point 15 and [ADR 0133](0133-extensions-add-build-servers.md) |

10. **`own-variables` can do no more than it says.** The names stand in the Compose file and on the install page.
    Refused are a name the service has already or one that a program loads code or settings from by itself, and any
    database. A service gets them with its next deployment; the extension deploys nothing. They are shown among the
    variables of the service, under the extension's name, and go when it goes.

### Its life

11. **What was agreed to is what runs.** The preview resolves the image to its digest. Installing carries a hash of
    everything on that page; if anything differs, the page is shown again. Only an administrator in the dashboard installs.
12. **Reviewed or not is said first**, under the name: a blue seal and "Reviewed by Servera", or an amber sign and
    "Not reviewed", each with what that means a press away. Reviewed means exactly those bytes. The list of reviewed
    ones comes with Servera and points to repositories of their own; anything else is installed from its address.
13. **It has a project of its own**, in a workspace of the system in which administrators can look and nobody can
    be a member. Changing or deleting it goes through the extension's page, so nothing is skipped.
14. **An update is something a person does.** They see what changes in image, permissions, links and settings.
    Removing tells the extension to clean up first. **Remove Anyway** lists what is left. After ten minutes without a
    sign of life, "What needs you" says so.

### Later, and why

15. **`build-servers` waits for a narrower network.** Today every server of an installation reaches every port of
    every other. A server that an extension ordered must reach only what a build needs. What the permission does is in
    [ADR 0133](0133-extensions-add-build-servers.md).
16. **The API for extensions is outside the promise of 1.0** until extensions by two authors have used it. The routes
    from which the apps read pages are inside it, since phones are updated when their owners like.

## Alternatives considered

- **A page of its own in a frame.** Any screen would be possible, and none would look or behave like Servera's. On a
  phone it is a website in an app, and it needs a public address and a second sign-in.
- **Plugins that run inside Servera.** One mistake stops everything, and nothing limits what they read.
- **Servera calls the extension for each page.** A slow one makes a slow dashboard, and a press could arrive twice.
- **Authors describe a simpler version for old apps.** Few would, and nobody would look at it.
- **Drop what an old app does not know.** The person would not see that something is missing.

## Consequences

- An extension is written once and is on every screen, also in apps whose authors never heard of it.
- Some screens cannot be made. The vocabulary grows by what extensions turn out to need, one block at a time.
- Each new block is work in every app and an older form in Servera. That is the price of one look.
- Servera limits what an extension does here. It cannot limit what it does on the internet with what it read, and
  the install page says so.
- Private installations can use extensions, except `build-servers`.
- There is one control plane, and this counts on it. What waits for an extension, its limits and how far it has heard
  are in memory; after a restart it is told to look at everything again, and presses that it had not taken are
  withdrawn. Its place in the logs is a line's number, which is safe because one writer stores them in order. A second
  control plane at the same time would need all of this in the database.
- The first two are ours and test different parts: **Errors** reads a lot and changes nothing; **Tripwire** reads
  almost nothing, adds something of its own and is called from outside. The third, **Neighbours**, talks to another
  installation, without anything of the Servera project in between.
