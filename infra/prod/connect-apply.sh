#!/usr/bin/env bash
# The last Terraform apply from a laptop. Lets GitHub apply from now on, each time after your approval
# (ADR-0124). Shows the plan and asks before it changes anything in Google Cloud. Safe to repeat.
# Works from any folder; needs terraform and gh, signed in as the person who will approve.
set -euo pipefail
cd "$(dirname "$0")"

./connect-plan.sh

repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"
me="$(gh api user --jq .id)"
env="repos/$repo/environments/apply"

# The approval goes on before the account that needs it exists.
gh api -X PUT "$env" --silent --input - <<JSON
{
  "reviewers": [{ "type": "User", "id": $me }],
  "prevent_self_review": false,
  "deployment_branch_policy": { "protected_branches": false, "custom_branch_policies": true }
}
JSON
branches="$(gh api "$env/deployment-branch-policies" --jq '.branch_policies[].name')"
grep -qx main <<<"$branches" || gh api -X POST "$env/deployment-branch-policies" -f name=main --silent

reviewer="$(gh api "$env" --jq '.protection_rules[] | select(.type == "required_reviewers") | .reviewers[0].reviewer.id')"
[ "$reviewer" = "$me" ] || { echo "GitHub didn't store the approval rule. Nothing was applied." >&2; exit 1; }

gh secret set TFVARS --repo "$repo" --env apply < terraform.tfvars

terraform apply
./connect-deploys.sh
