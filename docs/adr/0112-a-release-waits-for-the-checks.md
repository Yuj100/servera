# 0112. A release waits for the checks, and does not repeat them

- **Status:** Accepted
- **Date:** 2026-12-22
- **Refines:** [0021 Upgrade compatibility](0021-upgrade-compatibility.md)

## Context

A release took about 43 minutes from its tag. Before anything was built, its workflow ran the linters
and the whole test suite with the race detector, which CI had just run on the same commit; then the
images were built one after the other's tests, the edge under emulation for the foreign architecture.
A pause that long after every small fix makes fixes wait for each other, and running the same tests
twice on the same commit says nothing the first run did not.

## Decision

1. **The release does not test, it waits.** Its `checks` job looks for CI's run on `main` for exactly the
   commit of the tag and ends as that run ends. A commit that `main` never had is not released.
2. **It builds meanwhile.** Images and command line tools are built and pushed under their own version
   while CI runs. Nobody is offered them: an installation learns of a version from the GitHub release.
3. **One job publishes, last.** The GitHub release, `latest`, `v1.2` and the moving Postgres tags are set
   only after CI passed and the images were started and looked at.
4. **What can never be published twice waits.** The edge and the function runtimes have versions of their
   own that are pushed once; they are built only after CI has passed.
5. **CI itself is split** over machines by test, and the simulation runs its seeds in parallel. No test was
   taken out.

## Alternatives considered

- **Fewer tests before a release:** quicker, and the next broken upgrade is somebody's server.
- **Releasing what CI built:** one build for both would be quicker still, but every commit of `main`
  would then build and sign images for two architectures, and hardly any of them is ever released.

## Consequences

- `main` and the tag are pushed together, so CI and the release run side by side.
- If CI fails, images with the version's name exist and nothing points at them. The fix gets the next
  version; or the failed jobs are run again, when the failure was not the code's.
- The checks on real virtual machines (`scripts/upgrade-path-test.sh`, `scripts/regression.sh`) are run by
  hand for what a release changes, as before.
