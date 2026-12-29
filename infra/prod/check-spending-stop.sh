#!/usr/bin/env bash
# Run by terraform-apply.yml: shows what the spending stop did with the last budget messages
# (ADR-0129), and fails when the newest one didn't succeed. Only reads. Needs gcloud and REGION.
# Google's costs go no further than this: the job logs are public, so amounts are left out.
set -euo pipefail
runs="$(gcloud workflows executions list spending-stop --location "${REGION:?}" --limit 5 --format=json)"
jq -r '.[] | "\(.startTime) \(.state)"' <<<"$runs"

if [ "$(jq length <<<"$runs")" = 0 ]; then
  echo "::warning title=Spending stop::No budget message has reached it yet."
  exit 1
fi
newest="$(jq -r '.[0].name' <<<"$runs")"
run="$(gcloud workflows executions describe "$newest" --format=json)"
state="$(jq -r .state <<<"$run")"
if [ "$state" = ACTIVE ] || [ "$state" = QUEUED ]; then
  echo "::notice title=Spending stop::A budget message is being handled right now. Run this again in a minute."
  exit 0
fi
if [ "$state" != SUCCEEDED ]; then
  echo "::warning title=Spending stop::The last run didn't succeed. See docs/runbooks/alerts.md."
  exit 1
fi
case "$(jq -r .result <<<"$run")" in
  *"able to stop the site"*) echo "::notice title=Spending stop::The last budget message reached it, and it is able to stop the site." ;;
  *"under the limit"*) echo "::notice title=Spending stop::The last budget message reached it, and the bill is under the limit." ;;
  *"over the limit"*) echo "::warning title=Spending stop::The bill is over the limit: the site was taken offline." ;;
  *)
    echo "::warning title=Spending stop::The last run returned something this script doesn't know."
    exit 1
    ;;
esac
