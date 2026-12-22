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
   your `.env` names one on another server, that one is offered.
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

A folder with the name of a project that was made from one is a new version of it: the dialog says so,
and **Make a New Project** is there when it is not. Settings and values stay as they are; what the
folder needs since then is asked for or made.

A project from a folder does not deploy by itself. Drop the folder again, run `servera up` in it, or
connect a repository in the service's settings.

## What stays on your computer

- **Secrets**: `.env` files, private keys, files with access tokens. The dialog lists them. A copy of
  the names in a `.env`, without the values, goes along, so that Servera knows what is needed.
- **What is installed or built again there**: `node_modules`, `.venv`, `.next`, `target` and others.
- **`.git`**, and everything the folder's `.gitignore` or `.serveraignore` leaves out.
- **Links that lead out of the folder.**

The server applies the same rules once more to what arrives. It takes up to 1 GB packed (2 GB and
100,000 files unpacked), keeps a folder that nobody deploys for an hour, and then deletes it.

## From a terminal or an agent

```bash
cd shop
servera up                                  # asks what is missing, makes everything, links the directory
servera up --variable STRIPE_SECRET_KEY=…   # gives a value; --without NAME goes on without it
servera up --new                            # a new project, whatever the directory is linked to
```

In a directory that is linked already, `servera up` uploads a new version of that service, as before.
Without a terminal (in CI, for an agent) a missing value ends it before anything is made, with exit code
1 and `missing: STRIPE_SECRET_KEY (.env.example says "From the Stripe dashboard")`.

The MCP tool `deploy-directory` with `new: true` does the same: the agent reads what is missing, asks
you, and calls it again with `variables` or `without` ([MCP](mcp.md)). Through the API it is
`POST /plans` and `POST /plans/{planID}/apply`.

## On the Mac app

Servera for Mac still reads the folder itself
([ADR 0083](../adr/0083-deploy-a-dropped-folder-from-the-mac.md)). Three things differ:

- A folder dropped on a **project's card** is added to that project.
- A clone of a repository that Servera can build from offers to build from there, deployed again on every
  push. **Source → This folder** uploads the files on the Mac instead.
- What was made stays when a later step fails, and **Try Again** goes on from that step.
