#!/usr/bin/env bash
# Checks a running made-up-data stack (docs/features/mock-data.md): signs a test account in, opens the Areas and
# forecast pages, reads the two stored seasons from the history route, the avalanches of the map and the snow map, runs
# the video job and the digest once, and fails if any outside call had no stand-in. CI's compose-smoke job runs it. Needs curl, jq and sha256sum.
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
page "$us&view=discussion" "Made-up discussion for testing"
page "$us&view=avalanche" "Made-up forecast for testing"
page "$canada" "Rogers Pass"
page "$canada&view=avalanche" "Made-up forecast for testing" "Sample: storm slab on the ridge" \
  "2 avalanches reported within 31 miles in the last 7 days" "Heavy snowfall is expected"
for view in snowpack history; do
  page "$us&view=$view" "Red Mountain Pass"
  page "$canada&view=$view" "Rogers Pass"
done

# The stored season (docs/features/mock-season.md), from its October 1 to yesterday, or the first 250 days of it.
start=$(TZ=America/Vancouver date -d '84 days ago' +%Y-%m)
season=${start%-*}
[[ ${start#*-} > 09 ]] || season=$((season - 1))
from=$season-10-01
to=$(TZ=America/Vancouver date -d yesterday +%F)
longest=$(date -d "$from + 249 days" +%F)
[[ $to < $longest ]] || to=$longest
# seasonal <query> <area> <early-season days>: checks the area's days on GET /history.
seasonal() {
  curl -fsS --max-time 30 -H "Authorization: Bearer $token" "http://localhost:8080/history?$1&from=$from&to=$to" |
    jq -e --argjson early "$3" '
      (.days | length >= 80 and all(.weather != null and .station != null))
      and .stationStatus == "ok"
      and (.season.highDays | length == 3)
      and ([.days[] | select(.avalanche == null)] | length == 3)
      and ([.days[] | select(.avalanche.danger.upper.rating == "earlySeason")] | length == $early)' >/dev/null ||
    fail "the history of $2 from $from to $to is not the made-up season"
  echo "smoke: the history of $2 has its season from $from to $to"
}
seasonal "latitude=37.8986&longitude=-107.7123" "Red Mountain Pass" 0
seasonal "latitude=51.3009&longitude=-117.5195" "Rogers Pass" 43

# on_map <what> <query> <check>: checks GET /avalanche/map for western Canada and the US, over every season. The
# account doesn't read CAIC's avalanches, which the store has too.
on_map() {
  curl -fsS --max-time 60 -H "Authorization: Bearer $token" \
    "http://localhost:8080/avalanche/map?west=-125&south=36&east=-101&north=56&from=2010-10-01&to=$(date -u +%F)$2" |
    jq -e "([.sources[].id] == [\"avcan\"]) and ($3)" >/dev/null || fail "the avalanche map does not show $1"
  echo "smoke: the avalanche map shows $1"
}
on_map "groups" "" '.grouped and (.groups | length > 0) and .avalanches == [] and .summary.avalanches > 500'
on_map "single avalanches" "&month=2" '(.grouped | not) and (.avalanches | length >= 100) and .groups == []'

# The Areas map's Avalanches layer asks Medi's own route for the same.
layer="/areas/avalanches?west=-125&south=36&east=-101&north=56&from=2010-10-01&to=$(date -u +%F)"
page "$layer" '"grouped":true' '"count":'
page "$layer&month=2" '"grouped":false' '"trigger":"'

# The snow map: a tile of each layer, and both numbers at a point.
for layer in depth water; do
  type=$(curl -fsS --max-time 30 -o /dev/null -w '%{content_type}' -H "Authorization: Bearer $token" \
    "http://localhost:8080/snow/map/$layer/7/25/49") || fail "the snow map has no $layer tile"
  [ "$type" = image/png ] || fail "the snow map's $layer tile is $type"
done
curl -fsS --max-time 30 -H "Authorization: Bearer $token" \
  "http://localhost:8080/snow/map/point?latitude=37.8986&longitude=-107.7123" |
  jq -e '.depthInches > 0 and .waterInches > 0' >/dev/null || fail "the snow map has no snow at Red Mountain Pass"
echo "smoke: the snow map has its tiles and the snow at Red Mountain Pass"

# The scheduled runs would race the ones below.
"${compose[@]}" stop digest-cron
job() { "${compose[@]}" run --rm -T --no-deps --entrypoint "/app/$1" digest-cron "${@:2}"; }
job videoforecast -project demo-medi
page "$us&view=tomer" "What Chris Tomer says"

# The digest sends only from a person's send time to 6 hours after it (MEDI-780), and this runs at any hour. So
# the account gets 04:00 in a zone where it is 6 something in the morning now.
west=$((10#$(date -u +%H) - 6))
if [ "$west" -gt 12 ]; then west=$((west - 24)); fi
zone=$(printf 'Etc/GMT%+d' "$west")
curl -fsS --max-time 20 -X PUT -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -d "{\"sendAt\":\"04:00\",\"timeZone\":\"$zone\"}" http://localhost:8080/me/morning-email |
  jq -e '.waitUntil == "04:00"' >/dev/null || fail "the send time was not saved"
page /notifications "Morning email" "$zone"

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
