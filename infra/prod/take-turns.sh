#!/usr/bin/env bash
# A deploy and a Terraform apply must never run at the same time, and neither may starve the other.
# Whichever job started first goes first; when both started in the same second, the apply
# does. So an approved apply waits for the one deploy that was running, and every later deploy waits for it.
#   deploy   (deploy-prod.yml)     waits for an apply that started before this job
#   apply    (terraform-apply.yml) waits for a deploy that started before this job
# An apply that waits for Andy's approval hasn't started, so it holds back nothing.
# GitHub's own concurrency groups don't say whether such a job would hold its place, so they aren't used.
# Needs GH_TOKEN with actions: read, and gh.
set -euo pipefail
me="${1:-}"
case "$me" in
  deploy) other=apply workflow=terraform-apply.yml first='<=' minutes=25 ;;
  apply) other=deploy workflow=deploy-prod.yml first='<' minutes=80 ;;
  *) echo "usage: $0 deploy|apply" >&2; exit 2 ;;
esac
api="repos/${GITHUB_REPOSITORY:?}/actions"
pause="${TURN_PAUSE:-15}"

# The other workflow's job, if it runs now and started before this one.
ahead() {
  local mine runs run
  mine="$(gh api "$api/runs/${GITHUB_RUN_ID:?}/attempts/${GITHUB_RUN_ATTEMPT:?}/jobs" \
    --jq ".jobs[] | select(.name == \"$me\") | .started_at")" || return 1
  [ -n "$mine" ] || return 1
  runs="$(gh api "$api/workflows/$workflow/runs?status=in_progress" --jq '.workflow_runs[].id')" || return 1
  for run in $runs; do
    gh api "$api/runs/$run/jobs" \
      --jq ".jobs[] | select(.name == \"$other\" and .status == \"in_progress\" and .started_at $first \"$mine\") | .html_url" || return 1
  done
}

# GitHub can take a moment to list a job that has just started.
sleep "$pause"
for _ in $(seq "${TURN_LOOKS:-$((minutes * 4))}"); do
  if turn="$(ahead)"; then
    [ -n "$turn" ] || exit 0
    echo "Waiting for the $other that started first: $turn"
  else
    echo "GitHub didn't answer. Asking again."
  fi
  sleep "$pause"
done
echo "::error::Still not this $me's turn after $minutes minutes, so nothing was changed. Run this again when the $other is done."
exit 1
