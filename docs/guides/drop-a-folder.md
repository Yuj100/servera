# Drop a folder

Drag a project's folder, or a `.zip` of it, onto the dashboard and it goes online. No repository, no
Dockerfile and no settings are needed first.

- **Anywhere at home**: a new project, named after the folder.
- **Anywhere in a project**: added to it, in the environment in view.
- **Without a mouse**: **+ → Folder** opens the computer's own chooser. (Safari on an iPhone or iPad
  chooses folders from version 18.4 on; a `.zip` can be chosen on any.)
- **From a terminal**: `servera up` in the folder. **From an agent**: `deploy-directory`
  ([below](#from-a-terminal-or-an-agent)).

Servera reads the folder, says in a line what it becomes ("Next.js with Postgres"), and asks for what
only you can know. **Deploy** makes all of it at once: the project, its apps, the databases they need,
their variables and addresses. When one part cannot be made, none is
([ADR 0106](../adr/0106-one-planner-for-every-folder.md)).

## What a folder becomes

The first that matches:

| The folder has | It becomes |
| --- | --- |
| A Compose file | Its services, as an [import from Compose](compose.md) makes them; one with `build:` is built from the folder |
| A workspace (`pnpm-workspace.yaml`, `workspaces` in `package.json`) | One service for each app that starts; its libraries are built along |
| A Dockerfile, or an app [Railpack](https://railpack.com) builds: Node.js, Bun, Deno, Python, Go, Ruby, PHP, Java, Rust, .NET, Elixir | One service. A second Dockerfile for a worker, or a `worker:` in a `Procfile`, is a second one |
| Several such folders side by side (`frontend`, `backend`) | One service each, up to eight; more is refused |
| Pages: an `index.html`, or a site that is built into some (Vite, Astro) | A website |

The folder around a project may be dropped too. Photographs, documents, an app for a phone or the
inside of a project become nothing, and the dialog says what to drop instead.

## What it asks

Every variable the folder names (`.env.example`, a Prisma schema, a settings class, `${VAR}` in a
Compose file) gets its value from the first of these:

1. **A database** made with the app: `DATABASE_URL`, `REDIS_URL`, `DB_HOST` and the like refer to it
   ([variables](variables.md)). In a project that has one of that kind, choose it instead of a new one; when
   your `.env` names one on another server, that one is offered. Kept, the secrets in your `.env` go with
   it: what is in it was written with them. A Compose file brings its own.
2. **The address** the app gets, for a variable such as `SITE_URL` or `NEXTAUTH_URL`.
3. **A new secret**, for `AUTH_SECRET`, `SECRET_KEY` and others that only have to be secret.
4. **The example's own value**, or what running on a server means (`APP_ENV=production`).
5. **Your own `.env`**, when the folder has one. It is left out of what is packed: the browser reads its
   values, and they are sent only when you press **Deploy**.
6. **You.** Only what is left has a field, with the folder's own comment about it under it. **Deploy
   Without It** goes on when one is empty. What the app starts without is folded away as optional.

Tables are made where the framework says how: Prisma, Django, Rails and others run their
migrations before a new version answers. A SQLite file gets a [volume](volumes.md), so that it stays.

An installation without a domain runs the app all the same; it gets an address
[when there is one](domains.md).

## The same folder again

A folder you dropped before is a new version of what it became: the dialog says so, with the address, and
**Make a New Project** is there when it is not. Servera knows it by its name, by who dropped it and by what
it is, so a colleague's folder of the same name is something new; so is one with a name that says nothing,
such as `dist`, or a page alone. Drop it on its project to say that it belongs there. Settings and values
stay as they are; what the folder needs since then is asked for or made. What you went without stays that way.

In **Deployments** each version is called by what it brought: "server.js changed", "3 files changed". With
`servera up -m "Fix the price"` it has your words.

Of a Compose project, what is built from the folder gets the new version, with the variables it lacks. When
the file has changed otherwise (a port, a command, another service), the dialog says so: change that in the
project.

A project from a folder does not deploy by itself. Drop the folder again, run `servera up` in it, or
connect a repository in the service's settings.

## What stays on your computer

- **Secrets**: `.env` files, private keys, files with access tokens. The dialog lists them. Of a `.env` its
  names go along, so that Servera knows what is needed, and of its values only switches (`true`), ports,
  addresses of your own computer, paths of database files and what kind of database an address is for.
- **What is installed or built again there**: `node_modules`, `.venv`, `.next`, `target` and others.
- **`.git`**, and everything the folder's `.gitignore` or `.serveraignore` leaves out. On a Mac and on Windows
  a line counts in upper and in lower case, as for Git there; `!` takes back only what is written the same.
- **Links that lead out of the folder.**

A `.zip` or `.tar.gz` that you packed yourself is sent as it is. The server leaves the same things out
before it keeps anything, but they were on their way, and the values of a `.env` in it are not used: drop the
folder when it has secrets.

The server applies the same rules once more to what arrives. It takes up to 1 GB packed (2 GB and
100,000 files unpacked), keeps a folder that nobody deploys for an hour, and then deletes it.

## From a terminal or an agent

```bash
cd shop
servera up                                  # asks what is missing, makes everything, links the directory
servera up --variable STRIPE_SECRET_KEY=…   # gives a value; --without NAME goes on without it
servera up --new                            # a new project, whatever the directory is linked to
```

In a directory that went online this way, `servera up` makes the next version: planned like the first, with
the same things left out, and only what is new is asked for. A service that was not made from a folder
(`servera add`) gets the directory as it is, without what `.gitignore` names, as before.
Without a terminal (in CI, for an agent) a missing value ends it before anything is made, with exit code
1 and `missing: STRIPE_SECRET_KEY (.env.example says "From the Stripe dashboard")`.

The MCP tool `deploy-directory` with `new: true` does the same: the agent reads what is missing, asks
you, and calls it again with `variables` or `without` ([MCP](mcp.md)). Through the API it is
`POST /plans` and `POST /plans/{planID}/apply`; `service` names the service it is a new version of.

## In the apps

Servera for Mac takes a folder anywhere in its window and shows the same dialog. A folder dropped on a
**project's card** is added to that project. On an iPhone or iPad, **Add → Folder** opens Files: choose a
folder or a .zip there.

An installation older than this ability cannot plan a folder. The Mac app then reads it by itself, as before
([ADR 0083](../adr/0083-deploy-a-dropped-folder-from-the-mac.md)), and the iPhone shows no **Folder**.
