#!/usr/bin/env bash
# The last Terraform apply from a laptop. Lets GitHub apply from now on, each time after your approval
# (ADR-0124). Shows the plan and asks before it changes anything in Google Cloud. Safe to repeat.
# Works from any folder; needs terraform, jq, gcloud (signed in as the billing
# account's owner) and gh (signed in as the person who will approve).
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
branches="$(gh api "$env/deployment-branch-policies" --jq '.branch_policies[].name')"
[ "$reviewer" = "$me" ] && [ "$branches" = main ] || { echo "GitHub didn't store the approval rule for main only. Nothing was applied." >&2; exit 1; }

gh secret set TFVARS --repo "$repo" --env apply < terraform.tfvars

terraform apply

# The budget sits on the billing account. Granting roles there takes a billing administrator, so
# Terraform in GitHub can't manage these three.
project="$(terraform output -json github_variables | jq -r .GCP_PROJECT_ID)"
billing="$(sed -nE 's/^billing_account_id *= *"([^"]+)".*/\1/p' terraform.tfvars)"
grant() {
  gcloud billing accounts add-iam-policy-binding "$billing" --quiet >/dev/null \
    --member="serviceAccount:$1@$project.iam.gserviceaccount.com" --role="roles/billing.$2"
}
grant medi-tf-check viewer
grant medi-tf-apply viewer
grant medi-tf-apply costsManager

./connect-deploys.sh
