#!/usr/bin/env bash
# Run by terraform-apply.yml after its waits: moves the approved run to the newest main, so that a run
# approved late, or run again, can't put older infrastructure back. plan-summary.sh then applies only
# if that code still gives the plan Andy approved (ADR-0280).
set -euo pipefail
git fetch --quiet --depth=1 origin main
git checkout --quiet --detach FETCH_HEAD
echo "Planning from main at $(git rev-parse HEAD)."
