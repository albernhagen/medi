#!/usr/bin/env bash
# Plans infra/prod in GitHub Actions and prints only counts and resource names, because the repo's job
# logs are public. Needs TFVARS (the text of terraform.tfvars) and STATE_BUCKET.
#   pr      (terraform-plan.yml) compares with the last apply
#   check   (terraform-apply.yml) compares with what is live; sets the outputs `needed` and `plan`
#   apply   (terraform-apply.yml) plans again and applies, but only if the plan still equals APPROVED;
#           sets the output `settings` when the services' settings changed
set -euo pipefail
cd "$(dirname "$0")"
mode="${1:-pr}"
case "$mode" in
  pr) flags=(-lock=false -refresh=false) against="the last apply, not with what is live" ;;
  check) flags=(-lock=false) against="what is live" ;;
  apply) flags=(-lock-timeout=5m) against="what is live" ;;
  *) echo "usage: $0 [pr|check|apply]" >&2; exit 2 ;;
esac
: "${TFVARS:?This GitHub environment has no TFVARS secret. See docs/runbooks/deploys.md.}"

# On a laptop this would replace the real settings.
[ ! -e terraform.tfvars ] || { echo "terraform.tfvars exists. This script is for GitHub Actions; run terraform plan instead." >&2; exit 2; }

out="$(mktemp)"
planned="$(mktemp)"
printf '%s\n' "$TFVARS" > terraform.tfvars
trap 'rm -f "$out" "$planned" terraform.tfvars' EXIT

# Terraform's one-line headlines only, without what they quote: that can be a value.
failed() {
  grep -E '^(│ )?Error: ' "$out" | sed -E "s/^│ //; s/\"[^\"]*\"/\"...\"/g; s/[^ ]+@[^ ]+/.../g; s/^/::error::/" | sort -u | head -20 || true
  echo "::error::terraform $1 failed."
  exit 1
}

{
  terraform init -input=false -no-color -lockfile=readonly \
    -backend-config="bucket=$STATE_BUCKET" -backend-config="prefix=prod" &&
    terraform plan -input=false -no-color "${flags[@]}" -out="$planned"
} > "$out" 2>&1 || failed plan

# "No changes." can still come with outputs that change, which print as neither line.
summary="$(grep -m1 -E '^(Plan:|No changes\.)' "$out" || echo "Only outputs change.")"
# A name can hold a key, such as an address in google_x.a["me@example.com"].
changes="$(sed -nE 's/"[^"]*@[^"]*"/"..."/g; s/^  # (.+ (will|must) be .+)$/\1/p; s/^  # (.+ has moved to .+)$/\1/p' "$out")"
plan="$summary"$'\n'"$changes"
# Grants, roles and sign-in rules, by resource name.
access="$(grep -oE '^[^ ]*(_iam_|_workload_identity_)[^ ]*' <<<"$changes" || true)"

echo "::notice title=Terraform plan::$summary"
echo "${changes:-}"
{
  echo "### Terraform $mode"
  echo
  echo "$summary Compared with $against."
  if [ -n "$changes" ]; then
    echo
    echo '```text'
    echo "$changes"
    echo '```'
  fi
  if [ -n "$access" ]; then
    echo
    echo "**This changes who can do what in Google Cloud.** Read those lines in the PR before you approve: ${access//$'\n'/, }"
  fi
} >> "${GITHUB_STEP_SUMMARY:-/dev/null}"

case "$mode" in
  check)
    needed=true
    [[ "$summary" != "No changes."* ]] || needed=false
    {
      echo "needed=$needed"
      echo "plan<<END_OF_PLAN"
      echo "$plan"
      echo "END_OF_PLAN"
    } >> "$GITHUB_OUTPUT"
    ;;
  apply)
    # Bash drops trailing newlines from $(...), and so must both sides here.
    if [ "$(printf '%s' "$plan")" != "$(printf '%s' "${APPROVED:?}")" ]; then
      echo "::error::The plan is no longer the one you approved, so nothing was applied. Run this workflow again to see the new one."
      exit 1
    fi
    terraform apply -input=false -no-color "$planned" > "$out" 2>&1 || failed apply
    applied="$(grep -m1 -E '^Apply complete!' "$out" || echo "Applied.")"
    echo "::notice title=Terraform apply::$applied"
    echo "$applied" >> "${GITHUB_STEP_SUMMARY:-/dev/null}"
    if grep -q 'google_secret_manager_secret_version\.runtime_settings' <<<"$changes"; then
      echo "settings=true" >> "$GITHUB_OUTPUT"
    fi
    ;;
esac
