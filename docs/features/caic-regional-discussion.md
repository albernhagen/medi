# CAIC Regional Discussion

On a forecast page whose avalanche forecast comes from the Colorado Avalanche Information Center (CAIC), at most 3 accounts Andy picks see CAIC's full Regional Discussion and everyone else sees a link to CAIC's site (MEDI-84). CAIC's terms prohibit automated reading. Andy accepted that risk on 2026-12-26 for Andy's own account and on 2026-12-30 for one second account; turning on a third extends it again ([ADR-0068](../architecture/adr/0068-caic-regional-discussion-for-one-account.md), [ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md), [ADR-0239](../architecture/adr/0239-the-owner-picks-caic-readers-on-the-admin-page.md)).

## Product

- A "Regional Discussion" section sits under the avalanche forecast's text, inside "Read the full forecast" (MEDI-290), only for a point avalanche.org gives to CAIC. It loads on its own after the avalanche forecast; nothing shows while it loads.
- Someone who is turned on, or whom the setting names, sees the discussion word for word: its title (such as "Central Mountains"), the issue time in the point's time zone, a link to https://avalanche.state.co.us/ and the text, in the avalanche text section's style.
- Every other account sees one line saying CAIC writes a longer Regional Discussion on its site, with the link.
- An expired discussion shows only "No new CAIC discussion since {day}" (the day CAIC issued the last one) and the link.
- When CAIC has asked not to be read (robots.txt, or a 401, 403 or 429), the section says Medi stopped reading CAIC's site for a day, and shows the link.
- When the discussion fails to load, only this section says so, with the link; the rest of the avalanche forecast still shows.
- The daily digest email no longer quotes the discussion, for anyone (MEDI-472, [ADR-0191](../architecture/adr/0191-digest-links-to-medi-for-full-text.md)). Each CAIC area's block links to CAIC's page and to the area's page in Medi, where the named accounts read the full text. From MEDI-177 until then, the named accounts' emails quoted it ([ADR-0102](../architecture/adr/0102-caic-discussion-in-the-owners-daily-digest.md)). The digest job no longer reads it at all.

## Who reads it

- **The switch.** On the [Admin page](invites.md) every invited person has a switch, "CAIC's full Regional Discussion", on or off (MEDI-607). Turning it on asks first, because CAIC's terms prohibit automated reading. A change works within 60 seconds, with no deploy. Removing someone from the invite list deletes their choice, so inviting them again starts at off.
- **The setting.** Someone `MEDI_CAIC_OWNEREMAIL` names always reads the text. The Admin page shows them as on, says the server's settings decide it, and has no switch.
- **The limit is 3 people in all**, counting everyone the setting names, invited or not. The API refuses to turn on a fourth, and the page says the limit is 3. If more end up chosen, because the setting grew later, people the setting names come first and then the chosen ones by email. The rest get the link, and the page says so beside their switch.
- **When the choices can't be read,** everyone the setting doesn't name gets the link. The rest of the forecast page isn't affected.

## Setup

The switch needs no setup. To name accounts in the server's settings too, set `MEDI_CAIC_OWNEREMAIL` on the API to their sign-in emails, separated by commas, the owner's first, such as `owner@example.com,friend@example.com`. It has no default. The API asks CAIC's site only for someone who may read the text. Emails are compared after trimming and lower-casing and never logged. The API refuses to start with more than 3, or with an entry that isn't one address. Being named here doesn't invite anyone: the account must also be on the [invite list](invites.md). To change it in prod, follow [the runbook](../runbooks/caic-readers.md). In the compose stack, export it in your shell before `docker compose up`.

## Architecture

- `apps/api/internal/providers/caic` reads `GET /robots.txt`, `GET /avid/products/all?productType=regionaldiscussion&includeExpired=true` (a JSON list, one item per region, with `areaId`, `issueDateTime`, `expiryDateTime`, `publicTitle` and `message` HTML) and `GET /avid/products/all/area?...` (a GeoJSON FeatureCollection whose `properties.id` matches `areaId`). It uses the API's User-Agent, a 15-second timeout and body caps of 64 KB, 1 MB and 4 MB. A non-200 from the JSON pages is a `StatusError`.
- `apps/api/internal/avalanche/regional.go` is the `RegionalDiscussionService` behind its own port, `RegionalDiscussionProvider`. For each request it reads robots.txt first (kept a day; a 404 or other 4xx means no rule), then the outlines (kept a day), finds the region that holds the point, then the text (kept until the earliest expiry in it, at least an hour, at most a day). A failure is kept an hour. A robots.txt rule against the pages (`robots.go`, RFC 9309 matching) or a 401, 403 or 429 pauses every request for a day. The text goes through `SanitizeHTML`.
- `GET /avalanche/discussion?latitude=&longitude=` (signed in) answers `{status, source, discussion}`. `status` is `shown`, `link_only`, `paused`, `none` or `failed`; `discussion` (`title`, `issuedAt`, `expiresAt`, `expired`, `content`) is set only for `shown`. It asks `invites.Service.ReadsCAIC` who may read the text: the setting first, then the owner's choices, read from the invite list and remembered for at most 60 seconds. For anyone else it answers `link_only` and asks CAIC nothing. For a reader it first checks with the (cached) avalanche service that the point's center is CAIC, and answers 404 `not_caic` if it isn't. The answer has `Cache-Control: private, no-store`.
- `apps/web`: `app/forecast/caic-discussion.ts` (domain: ask only for a current CAIC forecast from avalanche.org; what the section shows), `lib/medi-api-client.ts` (`getCaicDiscussion`, which checks every field and caps the text at 50,000 characters), `app/forecast/load.ts` (`loadCaicDiscussion`, after the avalanche forecast) and `app/forecast/caic.tsx` (the streamed section).
- The digest job has no reader for the discussion since MEDI-472; a test in `apps/api/cmd/digest/regional_test.go` fails if its code reads CAIC's site again.
- Security: [CAIC Regional Discussion](../security/caic-regional-discussion.md).
