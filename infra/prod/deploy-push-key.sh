#!/usr/bin/env bash
# Makes the key that signs phone notifications, once (ADR-0283). Run by deploy-prod.yml before the
# services are updated. A second key would silently break every phone's sign-up, so it adds one only when
# Google says the secret has no version at all, in any state.
# Never prints the key or writes it to a file: job logs are public.
set -euo pipefail
secret=medi-push-private-key

# Rights from an apply that has just finished can take a few minutes to work, so a refusal is asked again.
looks="${PUSH_KEY_LOOKS:-5}"
versions=""
for look in $(seq "$looks"); do
  # As JSON, "none" is an explicit [], not just no output.
  versions="$(gcloud secrets versions list "$secret" --limit=1 --format=json --quiet)" && break
  versions=""
  [ "$look" = "$looks" ] || sleep "${PUSH_KEY_PAUSE:-30}"
done

case "$versions" in
  "[]") ;;
  *'"name"'*)
    echo "Phone notifications have a signing key, so it stays."
    exit 0
    ;;
  *)
    # Before the first apply Google refuses the question, because there is no such secret yet. If the
    # services already ask for a key that isn't there, Cloud Run refuses the new release by itself.
    echo "::warning::Can't tell whether phone notifications have a signing key, so none was made. If Terraform apply still waits for approval, approve it: a deploy follows and tries again."
    exit 0
    ;;
esac

if key="$(openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256)" &&
  printf '%s\n' "$key" | gcloud secrets versions add "$secret" --data-file=- --quiet >/dev/null; then
  echo "Made the signing key for phone notifications."
else
  echo "::error::Could not save a signing key for phone notifications, and the API needs one to start. Run this deploy again."
  exit 1
fi
