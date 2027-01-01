#!/usr/bin/env bash
# Run by restore-practice.yml (ADR-0373), which needs both steps:
#   check   restores the newest backup into a copy and counts the users and invites in it
#   delete  deletes the copy
# Every write names the copy, never the live database; restore-practice.tf holds the account to that too.
# The job logs are public: only counts, times and status numbers are printed, never what Google answered.
# Needs PROJECT_ID, and gcloud signed in.
set -euo pipefail
readonly copy=restore-practice
answer="$(mktemp)"
trap 'rm -f "$answer"' EXIT

die() {
  echo "::error title=Practice restore::$1"
  exit 1
}

# Calls Firestore. Leaves the HTTP status in $status (000 when nothing came back) and the body in $answer.
call() { # <method> <path> [body]
  local token
  : >"$answer"
  # A new token each time, because one lasts an hour and a restore can take longer.
  token="$(gcloud auth print-access-token)" || { status=000; return 0; }
  status="$(curl -sS --max-time 60 -X "$1" -o "$answer" -w '%{http_code}' -H @- \
    -H 'Content-Type: application/json' ${3:+--data "$3"} \
    "https://firestore.googleapis.com/v1/projects/${PROJECT_ID:?}/$2" <<<"Authorization: Bearer $token")" || status=000
}

# Google refuses while a restore still runs, so this keeps asking for 15 minutes.
delete_copy() {
  for _ in $(seq 60); do
    call GET "databases/$copy"
    if [ "$status" = 404 ] || jq -e .deleteTime "$answer" >/dev/null 2>&1; then
      echo "The copy is deleted."
      return 0
    fi
    if [ "$status" = 200 ]; then
      if jq -e '.deleteProtectionState == "DELETE_PROTECTION_ENABLED"' "$answer" >/dev/null; then
        call PATCH "databases/$copy?updateMask=deleteProtectionState" '{"deleteProtectionState":"DELETE_PROTECTION_DISABLED"}'
      fi
      call DELETE "databases/$copy"
    fi
    sleep 15
  done
  die "The copy $copy could not be deleted (Google answered $status), and it costs money until it is. Run this workflow again: it deletes an old copy first. See docs/runbooks/alerts.md."
}

count() { # <collection>
  local query
  query="$(jq -nc --arg from "$1" '{structuredAggregationQuery: {
    aggregations: [{alias: "n", count: {}}], structuredQuery: {from: [{collectionId: $from}]}}}')"
  # A database that was just made can take a moment to answer.
  for _ in $(seq 5); do
    call POST "databases/$copy/documents:runAggregationQuery" "$query"
    [ "$status" != 200 ] || break
    sleep 15
  done
  [ "$status" = 200 ] || die "The copy could not be read (Google answered $status)."
  n="$(jq -r '.[0].result.aggregateFields.n.integerValue' "$answer")" || n=
  [[ "$n" =~ ^[0-9]+$ ]] || die "Google's count of the copy could not be read."
}

check() {
  local backup made operation users invites
  call GET "locations/-/backups"
  [ "$status" = 200 ] || die "The list of backups could not be read (Google answered $status)."
  backup="$(jq -c '[.backups[]? | select(.state == "READY" and (.database | endswith("/databases/(default)")))]
    | max_by(.snapshotTime) // empty' "$answer")"
  [ -n "$backup" ] || die "There is no finished backup of the live database."
  made="$(jq -r '.snapshotTime[0:16] + "Z"' <<<"$backup")"
  jq -e --argjson now "$(date +%s)" '(.snapshotTime[0:19] + "Z" | fromdate) > $now - 2 * 86400' <<<"$backup" >/dev/null ||
    die "There is no backup from the last 2 days. The newest is from $made."

  call GET "databases/$copy"
  case "$status" in
    404) ;;
    200)
      echo "An earlier practice left its copy behind. Deleting that first."
      delete_copy
      sleep 360 # Google blocks the name for 5 minutes after a delete
      ;;
    *) die "Google didn't say whether an old copy exists (it answered $status)." ;;
  esac

  echo "Restoring the backup from $made into the separate database $copy."
  call POST "databases:restore" "$(jq -c --arg copy "$copy" '{databaseId: $copy, backup: .name}' <<<"$backup")"
  [ "$status" = 200 ] || die "Google refused the restore (it answered $status). After an earlier practice, wait 10 minutes before the next one."
  operation="$(jq -r '.name | sub("^projects/[^/]+/"; "")' "$answer")"
  [[ "$operation" == "databases/$copy/operations/"* ]] || die "Google's answer to the restore could not be read."

  for _ in $(seq 160); do # 80 minutes
    sleep 30
    call GET "$operation"
    # One missed answer doesn't end a restore.
    [ "$status" != 200 ] || ! jq -e .done "$answer" >/dev/null || break
  done
  jq -e .done "$answer" >/dev/null 2>&1 || die "The restore wasn't finished after 80 minutes."
  ! jq -e .error "$answer" >/dev/null || die "Google could not restore the backup (error $(jq -r '.error.code | numbers' "$answer"))."

  count users
  users="$n"
  count invites
  invites="$n"
  if [ "$users" = 0 ] || [ "$invites" = 0 ]; then
    die "The restored copy is empty or incomplete: $users users and $invites invites."
  fi
  echo "::notice title=Practice restore::The backup from $made works. The copy holds $users users and $invites invites."
}

case "${1:-}" in
  check) check ;;
  delete) delete_copy ;;
  *)
    echo "usage: $0 check|delete" >&2
    exit 2
    ;;
esac
