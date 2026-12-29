#!/usr/bin/env bash
# Points the medi-digest job at a new image, with the settings Terraform wrote (infra/prod/digest.tf).
# Run by deploy-prod.yml with IMAGE (by digest) and REGION set. It doesn't start the job.
set -euo pipefail

: "${IMAGE:?}" "${REGION:?}"
settings="$(gcloud secrets versions access latest --secret=medi-digest-runtime-settings)"
get() { jq -er "$1" <<<"$settings"; }

[ "$(get .version)" = 1 ] || { echo "::error::medi-digest-runtime-settings: unknown version" >&2; exit 1; }

# The env goes through a file, not a flag: it holds the sender's address and job logs are public.
env_file="$(mktemp)"
trap 'rm -f "$env_file"' EXIT
get .env >"$env_file"

flags=(
  "--image=$IMAGE"
  "--region=$REGION"
  "--env-vars-file=$env_file"
  "--set-secrets=$(get '.secrets | to_entries | map("\(.key)=\(.value)") | join(",")')"
  "--service-account=$(get .serviceAccount)"
  "--command=$(get .command)"
  "--args=$(get '.args | join(",")')"
  "--task-timeout=$(get .timeout)"
  "--max-retries=$(get .maxRetries)"
  "--cpu=$(get .cpu)"
  "--memory=$(get .memory)"
)
if [ "$(jq -r '.env.MEDI_DIGEST_FROM // ""' <<<"$settings")" = "" ]; then
  echo "::warning::digest_from is not set in terraform.tfvars, so a digest run would fail."
fi
gcloud run jobs update medi-digest "${flags[@]}" --quiet
