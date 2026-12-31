# Security: public marketing page

Covers the one page anyone can open without an account, `/welcome`, and `/robots.txt` (MEDI-592, [ADR-0243](../architecture/adr/0243-public-marketing-page.md)). What the page shows is in [welcome-page.md](../features/welcome-page.md).

## Entry points

| Entry point       | Who can reach it | Authn/authz | Note                                                            |
| ----------------- | ---------------- | ----------- | --------------------------------------------------------------- |
| `GET /welcome`    | Anyone           | None        | Fixed text and invented sample data; search engines may list it |
| `GET /robots.txt` | Anyone           | None        | Allows everything and names no path                             |
| `GET /`           | Anyone           | None        | Signed out, only a redirect to `/welcome`                       |

## What it exposes

- Fixed text about Medi's features, invented places and numbers (`apps/web/app/welcome/sample.ts`), and links to Open-Meteo, its licence and the two avalanche center sites.
- No user, email address, saved area, forecast or setting. The page takes no input.

## Why it can't raise API, Open-Meteo or Claude costs

- The page and its layout make no call to the Medi API or any outside service. Without the API there is no Open-Meteo or Claude call.
- `proxy.ts` removes the request's cookies and renews no session for it, so a made-up cookie causes no Firebase call either.
- The sample chart runs in the browser on data already in its script.

## Mitigations in place

- **One exact address.** `OPEN_PATHS` names `/welcome`, with no prefix. `apps/web/proxy.test.ts` walks `app/` and fails when any other route answers without a session.
- **Same answer for everyone.** No cookie reaches the page, so a signed-in visitor's page holds nothing of theirs.
- **Same policy.** It carries the content security policy with a fresh nonce, like every page, and is not cached.
- **Traffic is capped.** The web service runs at most one instance (`infra/prod/services.tf`), and the project's spending stop takes it offline at its limit ([prod-infra.md](prod-infra.md)).

## Open risks

| ID         | Risk                                                                                                                                                                                                                        | Severity | Status | Owner | Mitigation / next step                                                                                                                         |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-592 | A listed page draws crawlers and floods to the one web instance. That adds Cloud Run cost and can slow Medi for invited people; past the spending limit the site goes offline. `/sign-in` could already be flooded this way | low      | open   | Andy  | Accept while Medi is small: one instance and the spending stop bound the cost. If it happens, put a cache or rate limit in front of `/welcome` |
