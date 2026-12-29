#!/usr/bin/env bash
# Gives GitHub what it needs to show the Terraform plan on PRs: an environment `plan`, opened only by
# Andy Intelligence's secrets check, holding a copy of terraform.tfvars. Run it before the apply that
# adds planner.tf, and again after each change to terraform.tfvars. Safe to repeat. Works from any
# folder; needs gh, signed in.
set -euo pipefail
cd "$(dirname "$0")"
app=andy-intelligence-control

[ -s terraform.tfvars ] || { echo "infra/prod/terraform.tfvars is missing." >&2; exit 1; }
repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"
env="repos/$repo/environments/plan"

names="$(gh api "repos/$repo/environments?per_page=100" --jq '.environments[].name')"
if ! grep -qx plan <<<"$names"; then
  gh api -X PUT "$env" --silent
fi

# The check goes on before the settings go in.
rules="$(gh api "$env/deployment_protection_rules" --jq '.custom_deployment_protection_rules[] | select(.enabled) | .app.slug')"
if ! grep -qx "$app" <<<"$rules"; then
  id="$(gh api "$env/deployment_protection_rules/apps" \
    --jq ".available_custom_deployment_protection_rule_integrations[] | select(.slug == \"$app\") | .id")"
  [ -n "$id" ] || { echo "GitHub doesn't offer $app as a protection rule on $repo. Nothing was stored." >&2; exit 1; }
  gh api -X POST "$env/deployment_protection_rules" -F "integration_id=$id" --silent
fi

gh secret set TFVARS --repo "$repo" --env plan < terraform.tfvars
echo "PRs that change infra/prod can now show their plan."
