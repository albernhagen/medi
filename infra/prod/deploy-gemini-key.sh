#!/usr/bin/env bash
# Copies the GitHub secret GEMINI_API_KEY to Secret Manager when it changed. Run by deploy-prod.yml.
# Never prints the key: job logs are public.
set -euo pipefail
secret=medi-gemini-api-key
key="$(printf '%s' "${GEMINI_API_KEY:-}" | tr -d '[:space:]')"
if [ -z "$key" ]; then
  echo "::warning::The GitHub secret GEMINI_API_KEY is empty, so the key in Secret Manager stays as it is."
  exit 0
fi
current="$(gcloud secrets versions access latest --secret="$secret" 2>/dev/null)" || current=""
if [ "$current" = "$key" ]; then
  echo "The Gemini key hasn't changed."
elif printf '%s' "$key" | gcloud secrets versions add "$secret" --data-file=- --quiet >/dev/null; then
  echo "Saved the new Gemini key."
else
  # Before the first apply of video-forecast.tf there is no such secret yet.
  echo "::warning::Could not save the Gemini key. If Terraform apply still waits for approval, approve it: a deploy follows and tries again."
fi
