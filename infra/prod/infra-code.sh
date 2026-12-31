#!/usr/bin/env bash
# Prints the hash and the path of each infrastructure file in a commit. The paths are terraform-apply.yml's.
# Whole comment lines in firestore.rules don't count, by the same rule as in firestore.tf.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
commit="${1:?usage: $0 <commit>}"
git -c core.quotePath=false ls-tree -r "$commit" |
  grep -E $'\t''(infra/prod/[^/]+\.(tf|yaml)|infra/prod/\.terraform\.lock\.hcl|infra/modules/.+|\.terraform-version)$'
rules="$(git show "$commit:firestore.rules" | perl -0777 -pe 's/^[ \t]*\/\/.*\n//mg' | git hash-object --stdin)"
printf '%s\tfirestore.rules\n' "$rules"
