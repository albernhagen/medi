# CAIC Regional Discussion

On a forecast page whose avalanche forecast comes from the Colorado Avalanche Information Center (CAIC), one account sees CAIC's full Regional Discussion and everyone else sees a link to CAIC's site (MEDI-84). CAIC's terms prohibit automated reading; Andy accepted that risk on 2026-12-26 for Andy's own account only ([ADR-0068](../architecture/adr/0068-caic-regional-discussion-for-one-account.md)).

## Product

- A "Regional Discussion" section sits under the avalanche forecast's text, inside "Read the full forecast" (MEDI-290), only for a point avalanche.org gives to CAIC. It loads on its own after the avalanche forecast; nothing shows while it loads.
- The owner's account sees the discussion word for word: its title (such as "Central Mountains"), the issue time in the point's time zone, a link to https://avalanche.state.co.us/ and the text, in the avalanche text section's style.
- Every other account sees one line saying CAIC writes a longer Regional Discussion on its site, with the link.
- An expired discussion shows only that it expired, when, and the link.
- When CAIC has asked not to be read (robots.txt, or a 401, 403 or 429), the section says Medi stopped reading CAIC's site for a day, and shows the link.
- When the discussion fails to load, only this section says so, with the link; the rest of the avalanche forecast still shows.
- The daily digest email (MEDI-177) quotes the full discussion, in plain text with its title and issue time, in each CAIC area of the owner's email only, plus the link. Every other recipient's email has the one line and the link, never the text. With no owner set, no email has it. If CAIC can't be read for the owner, or its discussion has expired, that email keeps the link. Areas in the same region share one copy ([ADR-0102](../architecture/adr/0102-caic-discussion-in-the-owners-daily-digest.md)).

## Setup

Set `MEDI_CAIC_OWNEREMAIL` on the API to the owner's sign-in email, such as `owner@example.com`. It has no default: unset, nobody sees the text and the API never asks CAIC's site. It is compared after trimming and lower-casing, never logged, and the API refuses to start if it is set to something without an `@`. In the compose stack, export it in your shell before `docker compose up`.

## Architecture

- `apps/api/internal/providers/caic` reads `GET /robots.txt`, `GET /avid/products/all?productType=regionaldiscussion&includeExpired=true` (a JSON list, one item per region, with `areaId`, `issueDateTime`, `expiryDateTime`, `publicTitle` and `message` HTML) and `GET /avid/products/all/area?...` (a GeoJSON FeatureCollection whose `properties.id` matches `areaId`). It uses the API's User-Agent, a 15-second timeout and body caps of 64 KB, 1 MB and 4 MB. A non-200 from the JSON pages is a `StatusError`.
- `apps/api/internal/avalanche/regional.go` is the `RegionalDiscussionService` behind its own port, `RegionalDiscussionProvider`. For each request it reads robots.txt first (kept a day; a 404 or other 4xx means no rule), then the outlines (kept a day), finds the region that holds the point, then the text (kept until the earliest expiry in it, at least an hour, at most a day). A failure is kept an hour. A robots.txt rule against the pages (`robots.go`, RFC 9309 matching) or a 401, 403 or 429 pauses every request for a day. The text goes through `SanitizeHTML`.
- `GET /avalanche/discussion?latitude=&longitude=` (signed in) answers `{status, source, discussion}`. `status` is `shown`, `link_only`, `paused`, `none` or `failed`; `discussion` (`title`, `issuedAt`, `expiresAt`, `expired`, `content`) is set only for `shown`. For any account but the owner it answers `link_only` at once. For the owner it first checks with the (cached) avalanche service that the point's center is CAIC, and answers 404 `not_caic` if it isn't. The answer has `Cache-Control: private, no-store`.
- `apps/web`: `app/forecast/caic-discussion.ts` (domain: ask only for a current CAIC forecast from avalanche.org; what the section shows), `lib/medi-api-client.ts` (`getCaicDiscussion`, which checks every field and caps the text at 50,000 characters), `app/forecast/load.ts` (`loadCaicDiscussion`, after the avalanche forecast) and `app/forecast/caic.tsx` (the streamed section).
- `apps/api/cmd/digest/regional.go` adapts the same `RegionalDiscussionService` to the digest's port `digest.RegionalDiscussions` and turns the sanitized HTML into plain text (`summary.HTMLToText`); it builds the service only when the setting is present. `digest.Service` (`Options.CAICOwner`, `Options.Regional`) compares the recipient's email with the owner after trimming and lower-casing, and only then reads the discussion for areas with a CAIC forecast. It adds the text to a copy of the area's forecast, because forecasts are shared between recipients in one run. Shown text is capped like an NWS discussion (12,000 characters, less when the email must shrink).
- Security: [CAIC Regional Discussion](../security/caic-regional-discussion.md).
