# 0106. A folder is planned on the server, and made whole or not at all

- **Status:** Accepted
- **Date:** 2026-12-22
- **Supersedes in part:** [0083 Deploy a dropped folder from the Mac](0083-deploy-a-dropped-folder-from-the-mac.md) (where the plan is made)

## Context

Whoever has a folder and a server wants the folder online. Between the two stood a list of
questions: which service, which builder, which root directory, which port, which database, and which
of the twenty names in `.env.example` matter. Servera for Mac answers most of them (ADR 0083) by
looking at the folder. The dashboard took only a Compose file, `servera up` uploaded what was there and
let it crash when a value was missing, and an agent did the same through its tools.

Three programs that look at a folder would give three answers, and the one that is wrong is found by a
person whose app does not start.

## Decision

1. **One planner, in Go, on the server** (`internal/plan`): a file tree in, a plan out. It opens no
   connection, runs nothing and reads some fifty kinds of files by name. What it must say about 69
   sample folders lies beside them in `testdata/`; a rule changes together with the samples it changes.
   The dashboard, `servera up` and the tools for agents send the packed folder to `POST /plans` and show
   the answer.
2. **It asks only for what nobody else can know.** A value comes from the database made with the app,
   from the address the app gets, from a secret made on the spot, from the folder's own example, or from
   what running on a server means (`APP_ENV=production`). What is left is asked for, with the words the
   folder has about it. What the app starts without is not asked for.
3. **All of it or nothing.** `POST /plans/{id}/apply` writes the project, its services, their variables,
   volumes, addresses and deployments in one transaction of the database, which the store's functions
   join through the context. A missing value, a name taken meanwhile, a full disk or a server that stops
   in the middle leaves nothing behind. The plan's row is locked: two clicks make one project, and the
   second is told of the same one. When the answer to the commit itself is lost, that row says what
   became of it, and until it has, nothing is taken back.
4. **The archive is never unpacked to be looked at.** It is read twice as a stream, within limits on its
   size, the number and depth of its files and how far it may swell; a path that leaves the folder or a
   link that leads outside refuses all of it. What is kept for the build is written anew from what was
   understood.
5. **Secrets stay where they are.** `.env` files, private keys, `.git`, installed packages and build
   output are left out by whoever packs, from the one list `leave.json`, and once more by the server. Of
   a `.env` go the names, and of its values only what decides the plan and cannot be a secret: switches,
   ports, addresses of the person's own computer, the path of a database file, and what kind of database
   an address is for. The values follow with the answers, when Deploy is pressed. An archive that somebody
   packed is sent as it is, and only the server leaves out.
6. **An hour.** The packed folder waits an hour under the person who sent it, five at most, and is then
   deleted. Applied, it becomes the upload of the first deployments (ADR 0036). The plan is encrypted in
   the database, because a Compose file may have passwords in it.
7. **The same folder again is a new version, and planned like the first.** Every deployment of a folder
   remembers its name, who sent it, what it was and what it goes without on purpose
   (`source.folder`). Dropped where a new project would be made, a folder is offered as a new version only
   of what the same person's folder of that name became; one whose name says nothing (`dist`, a lone page)
   never is. Whoever names the project or the service decides it. Settings and values stay; only what the
   folder needs and they lack is added. A version is named by comparing the folder with the one the service
   was sent before it, file by file; the first, and one whose version before is gone, is "Uploaded".
8. **Of a stack, only what is built gets a new version**, with the variables its Compose file has and it
   lacks. What else changed in the file is said and not done: the file and the project are both edited by
   people, and nothing says which of them is right.

## Alternatives considered

- *The planner in every client.* The Mac app's stays until it asks the server too. Written three more
  times, it would drift within a week.
- *Compile it for the browser.* A plan before anything is sent, for two megabytes of WebAssembly, and it
  could still not know which databases the project has or which names are taken. The folder is sent anyway.
- *Create step by step and clean up on failure.* The clean-up is what fails when the server stops.
- *Ask a language model.* It would be right about more folders and wrong about some in a new way each
  time. An agent that uses the tools has read the folder itself.
- *Recognize a folder by the address of its project.* Addresses are unique in the installation, not in a
  workspace, and a colleague's `api` is not mine: his would have been replaced, and its database changed.
- *Look inside the running app for what it lacks.* It would have to crash first.

## Consequences

- The store's functions can take part in a transaction without a second version of each: the pool they
  use looks for one in the context. A function that starts goroutines or talks to a server must not be
  called with such a context.
- One thing is made outside the transaction: the bucket that replaces an S3 server of a Compose file. An
  apply that fails removes it; a crash in that second leaves an empty bucket that no service names. The
  copy of the folder is linked into the uploads before the commit; a crash leaves it there for the 14
  days every upload is kept.
- Reading a folder costs the server a pass over it. Two are read at a time, one of each person, for three
  minutes at most; a third waits.
- An agent's token makes a folder without a question ([ADR 0108](0108-ask-first.md)): it adds, or runs a
  new version of the project's own code. A service that is there gets no second address by it.
- A new framework is a rule and a sample, and every client knows it after the next upgrade.
- An older server answers 404 to `POST /plans`: `servera up` then uploads the way it did.
