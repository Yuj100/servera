# Recently deleted

What you delete is kept for a week: projects, environments, services and volumes, with their data,
settings, variables, domains and ports.

- **Right after deleting**, the message at the bottom of the dashboard has **Put Back**.
- **Later**, open **Recently Deleted** at the foot of the Projects page, or press ⌘K and type
  "deleted". What was deleted in one project is also in that project, under Settings → General.
  Each says how many days it has left.
- **From a terminal:**

  ```bash
  servera deleted            # what can be put back, and until when
  servera put-back postgres  # by name or ID
  ```

- **Your agent** can do it too: `list-deleted` and `put-back-deleted` ([MCP](mcp.md)).

What was running starts again from the image it ran, databases first. A database comes back with
every row it had: it was stopped, not restored from a backup.

## What may not come back as it was

Putting something back never takes anything from what exists now. You are told when

- a domain or port is used by another service by now: it stays there,
- the name is taken: it comes back as "name 2",
- the server a volume was on is gone: the service comes back stopped, ready for
  [a backup](backups.md),
- it had a [bucket](buckets.md): the bucket gets new keys, and its services start with them.

A pull request's preview environment is a copy and is not kept.

## Who can do what

Whoever may delete a thing may put it back: the owner of the workspace for a project, an admin for
the rest. When something is deleted with an API token, or by someone else, every open dashboard says
so and offers to put it back.

**Delete for Good**, in the menu at the end of a row, removes the data at once. Only a person signed in
to the dashboard can do that; an API token, and so an agent, cannot.

## How long

`SERVERA_KEEP_DELETED` in `/opt/servera/.env`, `168h` by default. With `0s` nothing is kept, and
deleting asks for the name again. The space of a deleted volume comes back when the time is over.

The reasons: [ADR 0100](../adr/0100-deleted-things-can-be-put-back.md).
