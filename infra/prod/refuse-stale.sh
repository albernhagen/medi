#!/usr/bin/env bash
# Run by terraform-apply.yml before it plans: stops when main has newer infrastructure than this run's
# commit, so that Andy is only asked about the newest.
set -euo pipefail
code="$(dirname "$0")/infra-code.sh"
git fetch --quiet --depth=1 origin main
mine="$("$code" HEAD)"
newest="$("$code" FETCH_HEAD)"
[ "$mine" != "$newest" ] || exit 0
echo "::error::main has newer infrastructure than this run, so nothing was applied. Approve the newest run instead, or start one with Run workflow."
# The files that differ, by name.
printf '%s\n' "$mine" "$newest" | sort | uniq -u | cut -f2 | sort -u
exit 1
