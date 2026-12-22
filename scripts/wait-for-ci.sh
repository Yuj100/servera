#!/usr/bin/env bash
# Waits until CI has passed on main for the commit checked out here; fails when it failed, or when
# main never had that commit. The release workflow builds while CI runs and publishes behind this.
# Needs gh with GH_TOKEN and GITHUB_REPOSITORY, as in GitHub Actions.
set -euo pipefail

commit=$(git rev-parse HEAD)
started=$SECONDS
last=
while :; do
  # The newest run of this commit on main. GitHub not answering once is no reason to give up.
  run=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow ci.yml --branch main --event push --commit "$commit" --limit 1 \
    --json status,conclusion,url --jq '.[0] // empty | [.status, .conclusion, .url] | join(" ")') || run=$last
  if [ -z "$run" ] && (( SECONDS - started > 300 )); then
    echo "::error::CI has not run on main for $commit: push it to main, then run this job again"
    exit 1
  fi
  case "$run" in
    "completed success "*) echo "CI passed: ${run##* }"; exit 0 ;;
    "completed "*) echo "::error::CI did not pass (${run#completed }): nothing is published. Run its failed jobs again, then this one, or fix it and tag anew"; exit 1 ;;
  esac
  if (( SECONDS - started > 2700 )); then
    echo "::error::CI has not finished in 45 minutes: ${run##* }"
    exit 1
  fi
  [ "$run" = "$last" ] || echo "waiting for CI: ${run:-not started yet}"
  last=$run
  sleep 10
done
