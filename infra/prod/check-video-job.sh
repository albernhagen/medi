#!/usr/bin/env bash
# Run by terraform-apply.yml: shows how the last runs of Chris Tomer's video job ended, and fails when
# the newest one failed. Only reads. Needs gcloud.
# The job logs are public: only known words, the video's ID and a status number are printed, never an
# error's text.
set -euo pipefail
filter='resource.type="cloud_run_job" AND resource.labels.job_name="medi-video-forecast" AND textPayload:"msg=\"video transcript"'
lines="$(gcloud logging read "$filter" --freshness=2d --limit=12 --format=json)"
runs="$(jq -r '
  def id: (.textPayload | capture(" video=(?<v>[A-Za-z0-9_-]{11})( |$)").v) // "none";
  # The message comes before any error text, which must never decide the outcome.
  def ran($m): .textPayload | test("^time=[^ ]+ level=[A-Z]+ msg=\"video transcript " + $m + "\"( |$)");
  .[] | .timestamp[0:16] + "Z " +
    (if ran("run") and (.textPayload | test(" outcome=stored video=[^ ]*$")) then "stored " + id
     elif ran("run") and (.textPayload | test(" outcome=\"already stored\" video=[^ ]*$")) then "already stored " + id
     elif ran("run") and (.textPayload | test(" outcome=\"no matching video\" video=[^ ]*$")) then "no matching video"
     elif ran("not stored: today.s Gemini requests are used up[^\"]*") then "daily limit reached " + id
     elif ran("not stored; the last stored one stays") then
       "failed " + id + ((.textPayload | capture(" service=\"(?<s>Gemini API|YouTube Data API)\" status=(?<n>[0-9]{3})$") | " \(.s) \(.n)") // "")
     else "unknown" end)' <<<"$lines")"

if [ -z "$runs" ]; then
  echo "::warning title=Tomer's video::No run in the last 2 days."
  exit 1
fi
echo "$runs"
newest="$(head -n 1 <<<"$runs")"
case "$newest" in
  *"Z stored "* | *"Z already stored "* | *"Z no matching video") echo "::notice title=Tomer's video::Last run: $newest" ;;
  *)
    echo "::warning title=Tomer's video::Last run: $newest. See docs/runbooks/alerts.md."
    exit 1
    ;;
esac
