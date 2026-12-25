# Extensions

An extension is an app that adds something to Servera: it shows a page of its own, and does what you let it
do. It runs in a container on your installation, like any other app
([ADR 0129](../adr/0129-extensions.md)). They are in **Settings → Extensions**, for administrators.

## Install one

The ones whose code Servera has read are listed under **Reviewed by Servera**. Any other is installed with
**Install from an Address…**: the address of its Compose file. On GitHub that is the page of the file, in a
branch, a tag or a commit.

Before anything is installed you see what it asks for:

- **Whether it was reviewed.** A blue seal says that Servera has read the code of exactly this version. An
  amber sign says that nobody at Servera has: install it only if you trust who made it. Point at either, or
  tap it, for what it means.
- **What it can do.** Everything that is not on this list is refused by Servera, whatever the extension tries.
- **Which projects it may see.** None is chosen for you.
- **What it runs**, where its file gives a known image a command or a user of its own.
- **Its settings**, such as a key of another service.

Servera cannot limit what an extension does on the internet. What you let it see, it can send elsewhere.

If the extension changes between your reading and your pressing Install, nothing is installed: you see the
new list and decide again.

## Use it

Its page opens from the list, from Search by its name, and from **Needs You** when it has something to say.
Servera draws the page; the extension only says what is on it. Whose page it is stands on every page and in
every dialog.

A button works where you press it. When that takes longer, **Still working on it** appears, and you can
leave: it goes on, and a message says how it ended. When the extension has not been heard from for two
minutes its page shows the last it sent, with the time, and its buttons are off.

Variables that an extension added to a service stand in the service's **Variables** under the extension's
name. Only the extension changes them.

## Change, update, remove

⋯ on its page has:

| | |
|---|---|
| **Settings…** | Its projects and settings. A secret is not shown again; leave it empty to keep it |
| **Logs**, **Deployments** | Those of its container |
| **Update…** | What is different in the new version, before it runs |
| **Go Back…** | To the version before the last update |
| **Remove…** | It takes back what it made first, then it goes with its data |

If it does not finish leaving, its page lists what is still there. **Remove Anyway…** removes it at once, and
what it made elsewhere stays there until you take it away.
