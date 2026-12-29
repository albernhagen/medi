#!/usr/bin/env bash
# Run once, after the terraform apply that adds deployer.tf, and again only if its
# github_variables output changes. Tells GitHub where to deploy, then starts a deploy. None of the
# values is a secret. Works from any folder; needs terraform, gh (signed in) and jq.
set -euo pipefail
cd "$(dirname "$0")"

variables="$(terraform output -json github_variables)"
repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"

while IFS=$'\t' read -r name value; do
  gh variable set "$name" --repo "$repo" --body "$value" </dev/null
done < <(jq -r 'to_entries[] | [.key, .value] | @tsv' <<<"$variables")

gh workflow run deploy-prod.yml --repo "$repo" --ref main
echo "Deploy started: https://github.com/$repo/actions/workflows/deploy-prod.yml"
