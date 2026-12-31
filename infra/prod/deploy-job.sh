#!/usr/bin/env bash
# Points a Cloud Run job at a new image, with the settings Terraform wrote (digest.tf, video-forecast.tf,
# forecastcheck.tf, benchmark.tf, alertcheck.tf).
# Run by deploy-prod.yml as `deploy-job.sh <job>`, with IMAGE (by digest) and REGION set. It doesn't
# start the job.
set -euo pipefail
job="${1:?usage: deploy-job.sh <job>}"

: "${IMAGE:?}" "${REGION:?}"
settings="$(gcloud secrets versions access latest --secret="$job-runtime-settings")"
get() { jq -er "$1" <<<"$settings"; }

[ "$(get .version)" = 1 ] || { echo "::error::$job-runtime-settings: unknown version" >&2; exit 1; }

# The env goes through a file, not a flag: it holds the sender's address and job logs are public.
env_file="$(mktemp)"
trap 'rm -f "$env_file"' EXIT
get .env >"$env_file"

# An empty flag value isn't the same as none, so a job without env or secrets clears them.
if [ "$(jq '.env | length' <<<"$settings")" = 0 ]; then
  env_flag=--clear-env-vars
else
  env_flag="--env-vars-file=$env_file"
fi
if [ "$(jq '.secrets | length' <<<"$settings")" = 0 ]; then
  secrets_flag=--clear-secrets
else
  secrets_flag="--set-secrets=$(get '.secrets | to_entries | map("\(.key)=\(.value)") | join(",")')"
fi

flags=(
  "--image=$IMAGE"
  "--region=$REGION"
  "$env_flag"
  "$secrets_flag"
  "--service-account=$(get .serviceAccount)"
  "--command=$(get .command)"
  "--args=$(get '.args | join(",")')"
  "--task-timeout=$(get .timeout)"
  "--max-retries=$(get .maxRetries)"
  "--cpu=$(get .cpu)"
  "--memory=$(get .memory)"
)
if [ "$job" = medi-digest ] && [ "$(jq -r '.env.MEDI_DIGEST_FROM // ""' <<<"$settings")" = "" ]; then
  echo "::warning::digest_from is not set in terraform.tfvars, so a digest run would fail."
fi
gcloud run jobs update "$job" "${flags[@]}" --quiet
