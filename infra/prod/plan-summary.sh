#!/usr/bin/env bash
# Run by terraform-plan.yml: plans infra/prod and prints only counts and resource names, because the
# repo's job logs are public. Needs TFVARS (the text of terraform.tfvars) and STATE_BUCKET.
set -euo pipefail
cd "$(dirname "$0")"
: "${TFVARS:?The plan environment has no TFVARS secret. Run infra/prod/connect-plan.sh.}"

# On a laptop this would replace the real settings.
[ ! -e terraform.tfvars ] || { echo "terraform.tfvars exists. This script is for GitHub Actions; run terraform plan instead." >&2; exit 2; }

out="$(mktemp)"
printf '%s\n' "$TFVARS" > terraform.tfvars
trap 'rm -f "$out" terraform.tfvars' EXIT

rc=0
{
  terraform init -input=false -no-color -lockfile=readonly \
    -backend-config="bucket=$STATE_BUCKET" -backend-config="prefix=prod" &&
    terraform plan -input=false -no-color -lock=false -refresh=false
} > "$out" 2>&1 || rc=$?

if [ "$rc" -ne 0 ]; then
  # Terraform's one-line headlines only, without what they quote: that can be a value.
  grep -E '^(│ )?Error: ' "$out" | sed -E "s/^│ //; s/\"[^\"]*\"/\"...\"/g; s/[^ ]+@[^ ]+/.../g; s/^/::error::/" | sort -u | head -20 || true
  echo "::error::terraform plan failed. Run it locally for the details."
  exit 1
fi

# "No changes." can still come with outputs that change, which print as neither line.
summary="$(grep -m1 -E '^(Plan:|No changes\.)' "$out" || echo "Only outputs change.")"
# A name can hold a key, such as an address in google_x.a["me@example.com"].
changes="$(sed -nE 's/"[^"]*@[^"]*"/"..."/g; s/^  # (.+ (will|must) be .+)$/\1/p; s/^  # (.+ has moved to .+)$/\1/p' "$out")"

echo "::notice title=Terraform plan::$summary"
echo "${changes:-}"
{
  echo "### Terraform plan"
  echo
  echo "$summary Compared with the last apply, not with what is live."
  if [ -n "$changes" ]; then
    echo
    echo '```text'
    echo "$changes"
    echo '```'
  fi
} >> "${GITHUB_STEP_SUMMARY:-/dev/null}"
