# 0131. What stays the same from 1.0 on

- **Status:** Accepted
- **Date:** 2026-12-25
- **Related:** [0021 Upgrade compatibility rules](0021-upgrade-compatibility.md) (the installation itself),
  [0046 OpenAPI from declared routes](0046-openapi-from-declared-routes.md), [0129 Extensions](0129-extensions.md)

## Context

The roadmap promised in one sentence that from 1.0 on the API, the CLI, `servera.ts` and "the template
format" change only in ways that keep working. A promise can be made wider later, but not narrower, and
this one did not say what it is about: all 379 operations would have counted, those between Servera's own
servers too, webhooks would not, `servera.json` was not named, and "the template format" could be read as
the stored form of a saved template, which ADR 0124 keeps free. Nor did it say what a change that keeps
working is. An app that fails on a status it does not know makes every new status a break.

## Decision

1. **The promise has a page of its own**, [What stays the same](../guides/what-stays-the-same.md): what is
   covered, what can be added at any time, and what is not covered. The roadmap links it.
2. **Clients pass over what they do not know.** New fields and new values come with any release. The
   document of the API says so, and our own apps read an unknown value instead of failing.
3. **Files are strict.** A key that this CLI does not know is refused with its path. Passing over it would
   apply half of a file and report that the environment matches. Strictness cannot be added later, as it would
   refuse files that worked.
4. **Changed before 1.0, because it could not be changed after:** a restore answers at once unless asked to
   wait; a limit above the highest gives the highest; `config plan --json` is an object; a failed test
   restore fails with `--json` too; leaving `autoDeploy` out keeps it as it is; the CLI keeps what it
   does not know in its own file, says its version, and offers a final release only final releases.

## Alternatives considered

- **Marking every route as stable or internal in the document.** It adds 60 to 100 marks that have to be kept
  right. A list of prefixes says the same, and marks can still be added.
- **A version number in `servera.json` and `servera.ts`.** Not needed while unknown keys are refused: the
  first release that needs one can add it, and older CLIs stop at it.
- **Promising the extensions' API as well.** Two extensions, both ours, are too few to know what is wrong with it.

## Consequences

- A change to something covered needs a new route, field or flag beside the old one, and a release that says
  the old one goes.
- Tests that read a value nobody knows belong to every client of ours.
