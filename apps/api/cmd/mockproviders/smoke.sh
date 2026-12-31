#!/usr/bin/env bash
# Checks a running made-up-data stack (docs/features/mock-data.md): signs a test account in, opens the Areas and
# forecast pages, runs the video job and the digest once, and fails if any outside call had no stand-in. CI's
# compose-smoke job runs it. Needs curl, jq and sha256sum.
set -euo pipefail
cd "$(dirname "$0")/../../../.."

compose=(docker compose -f compose.yaml -f compose.mock.yaml)
email=friend1@example.com

fail() {
  echo "smoke: $*" >&2
  exit 1
}

# The sign-in page's own call to the Auth emulator, with the same made-up Google account.
subject=$(printf %s "$email" | sha256sum | cut -c1-28)
account=$(jq -nr --arg sub "$subject" --arg email "$email" '{sub: $sub, email: $email, email_verified: true} | tojson | @uri')
token=$(jq -n --arg account "$account" \
  '{postBody: "id_token=\($account)&providerId=google.com", requestUri: "http://localhost", returnSecureToken: true}' |
  curl -fsS --max-time 20 -H 'Content-Type: application/json' -d @- \
    'http://localhost:9099/identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key=demo-medi-key' | jq -er .idToken)

# page <path> <text>...: opens a page as the test account and checks that it holds every text.
page() {
  local path=$1 body text
  shift
  body=$(curl -fsS --max-time 90 -b "medi_session=$token" "http://localhost:3000$path") || fail "$path did not open"
  for text in "$@"; do
    grep -qF -- "$text" <<<"$body" || fail "$path does not show \"$text\""
  done
  echo "smoke: $path shows $*"
}

page /areas "Red Mountain Pass" "Berthoud Pass" "Snoqualmie Pass" "Rogers Pass"
us="/forecast?latitude=37.8986&longitude=-107.7123"
canada="/forecast?latitude=51.3009&longitude=-117.5195"
page "$us" "Red Mountain Pass"
page "$us&view=weather" "Made-up discussion for testing"
page "$us&view=avalanche" "Made-up forecast for testing"
page "$canada" "Rogers Pass"
page "$canada&view=avalanche" "Made-up forecast for testing" "Sample: storm slab on the ridge" "Heavy snowfall is expected"
for view in snowpack history; do
  page "$us&view=$view" "Red Mountain Pass"
  page "$canada&view=$view" "Rogers Pass"
done

# The scheduled runs would race the ones below.
"${compose[@]}" stop digest-cron
job() { "${compose[@]}" run --rm -T --no-deps --entrypoint "/app/$1" digest-cron "${@:2}"; }
job videoforecast -project demo-medi
page "$us&view=weather" "What Chris Tomer says"

digest=$(job digest -project demo-medi -smtp mailpit:1025 -avalanche-samples)
echo "$digest"
if grep -q "Sent 1 of" <<<"$digest"; then
  id=$(curl -fsS --max-time 20 "http://localhost:8025/api/v1/search?query=to:$email" | jq -er '.messages[0].ID') || fail "no email to $email"
  text=$(curl -fsS --max-time 20 "http://localhost:8025/api/v1/message/$id" | jq -er .Text) || fail "the email could not be read"
  grep -qF "What Chris Tomer says" <<<"$text" || fail "the email has no \"What Chris Tomer says\""
  echo "smoke: the email shows What Chris Tomer says"
elif grep -q "1 already had today's" <<<"$digest"; then
  echo "smoke: the scheduled digest sent today's email before the video job ran; its text was not checked"
else
  fail "the digest sent no email"
fi

unmocked=$(curl -fsS --max-time 20 http://localhost:8899/_mock/log | jq -c .unmocked)
[ "$unmocked" = "{}" ] || fail "outside calls with no stand-in: $unmocked"
echo "smoke: every outside call had a stand-in"
