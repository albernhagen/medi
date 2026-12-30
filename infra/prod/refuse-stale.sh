#!/usr/bin/env bash
# Run by terraform-apply.yml: stops when main has newer infrastructure than this run's commit. Re-running
# an old run, or approving it late, would put the old infrastructure back. The paths are the workflow's.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
git fetch --quiet --depth=1 origin main
newer="$(git diff --name-only HEAD FETCH_HEAD -- ':(glob)infra/prod/*.tf' ':(glob)infra/prod/*.yaml' \
  infra/prod/.terraform.lock.hcl infra/modules firestore.rules .terraform-version)"
[ -z "$newer" ] || {
  echo "::error::main has newer infrastructure than this run, so nothing was applied. Reject this run and approve the newest one, or start a new one with Run workflow."
  echo "$newer"
  exit 1
}
