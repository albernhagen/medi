#!/usr/bin/env bash
# Rolls a bad release back (ADR-0111). deploy-prod.yml runs it three times, with REGION and
# PROJECT_ID set:
#   save   before shipping: records what serves now, in $GITHUB_OUTPUT; fails while the site is offline
#   watch  after shipping: counts the new revisions' server errors for MINUTES (10); fails if they jump
#   back   when anything failed: returns to what `save` recorded (API_BEFORE, WEB_BEFORE, DIGEST_BEFORE)
set -euo pipefail
: "${REGION:?}"

serving() { # <service>: the revision with all the traffic, empty when it is split
  gcloud run services describe "$1" --region "$REGION" --format=json |
    jq -r '[.status.traffic[]? | select((.percent // 0) > 0)] | if length == 1 then .[0].revisionName else "" end'
}

digest_image() {
  gcloud run jobs describe medi-digest --region "$REGION" --format=json |
    jq -r '.spec.template.spec.template.spec.containers[0].image'
}

# The spending stop scales medi-web to zero by hand, and no new revision can start until that is undone.
stopped() {
  gcloud run services describe medi-web --region "$REGION" --format=json |
    jq -e '.metadata.annotations // {} | ."run.googleapis.com/scalingMode" == "manual" and ."run.googleapis.com/manualInstanceCount" == "0"' >/dev/null
}

save() {
  if stopped; then
    echo "::error::The site is offline, most likely by the spending stop, so nothing was deployed. See docs/runbooks/alerts.md, \"The spending stop\"."
    return 1
  fi
  {
    echo "api=$(serving medi-api)"
    echo "web=$(serving medi-web)"
    echo "digest=$(digest_image)"
  } | tee -a "$GITHUB_OUTPUT"
}

# Prints "<server errors> <all requests>" for one revision since $2.
count() {
  local filter='metric.type="run.googleapis.com/request_count" AND resource.type="cloud_run_revision" AND resource.labels.revision_name="'"$1"'"'
  curl -fsS --max-time 20 -G "https://monitoring.googleapis.com/v3/projects/${PROJECT_ID:?}/timeSeries" \
    -H "Authorization: Bearer $(gcloud auth print-access-token)" \
    --data-urlencode "filter=$filter" \
    --data-urlencode "interval.startTime=$2" \
    --data-urlencode "interval.endTime=$(date -u +%FT%TZ)" |
    jq -r '[.timeSeries[]? | {bad: (.metric.labels.response_code_class == "5xx"), n: ([.points[].value.int64Value | tonumber] | add)}]
      | "\([.[] | select(.bad) | .n] | add // 0) \([.[].n] | add // 0)"'
}

# Bad: at least 5 server errors that are also a fifth of the requests, so one unlucky source never
# undoes a release. Metrics arrive a few minutes late, which is why it looks every minute to the end.
watch() {
  local start api web minute revision errors total answer
  start="$(date -u +%FT%TZ)"
  api="$(serving medi-api)"
  web="$(serving medi-web)"
  for ((minute = 1; minute <= ${MINUTES:-10}; minute++)); do
    sleep "${PAUSE:-60}"
    for revision in "$api" "$web"; do
      if ! answer="$(count "$revision" "$start")"; then
        echo "::warning::Could not read the error count of $revision (minute $minute)."
        continue
      fi
      read -r errors total <<<"$answer"
      echo "minute $minute: $revision answered $total requests, $errors with a server error"
      if ((errors >= 5 && errors * 5 >= total)); then
        echo "::error::$revision answered $errors of $total requests with a server error."
        return 1
      fi
    done
  done
}

back() {
  local pair service before now failed=0
  for pair in "medi-web=${WEB_BEFORE:-}" "medi-api=${API_BEFORE:-}"; do
    service="${pair%%=*}"
    before="${pair#*=}"
    now="$(serving "$service")" || now=""
    if [ -z "$before" ]; then
      echo "::error::$service: traffic was split before this deploy, so check it by hand."
      failed=1
    elif [ "$now" = "$before" ]; then
      echo "$service still runs $before."
    elif gcloud run services update-traffic "$service" --region "$REGION" --to-revisions="$before=100" --quiet; then
      echo "::warning::$service went back from ${now:-unknown} to $before."
    else
      echo "::error::$service could not go back to $before."
      failed=1
    fi
  done
  if [ -n "${DIGEST_BEFORE:-}" ] && [ "$(digest_image)" != "$DIGEST_BEFORE" ]; then
    gcloud run jobs update medi-digest --region "$REGION" --image "$DIGEST_BEFORE" --quiet || failed=1
  fi
  echo "The commit is still on main. Revert or fix it, or the next deploy ships it again." |
    tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
  return "$failed"
}

case "${1:-}" in
  save | watch | back) "$1" ;;
  *) echo "usage: $0 save|watch|back" >&2; exit 2 ;;
esac
