# Security: avalanche forecast on the page

The `/forecast` page shows avalanche.org's forecast text, which the API passes on as HTML (MEDI-102, [feature](../features/avalanche-forecast-page.md)). The route itself is covered in [avalanche forecast route](avalanche-forecast.md).

## Entry points

- The Next.js server calls `GET /avalanche/forecast` at `MEDI_API_URL` for a point outside Canada. The browser never calls the API (ADR-0032).

## Mitigations in place

- **Text from the center is never set as HTML.** The API already cuts it down to basic tags (`sanitize.go`), but the page doesn't rely on that. `app/forecast/center-html.ts` keeps only the same short list of tags and builds a tree; React elements are made from it, and every word is a React text node. There is no `dangerouslySetInnerHTML`.
- Every attribute is dropped except a link's `href`, and that only when it parses as an `http:` or `https:` address. `javascript:`, `data:` and other schemes keep their words as plain text. Event handlers (`onerror`, `onclick`) and `style` never reach the page.
- `script`, `style`, `iframe`, `object`, `svg`, `math`, `template` and similar tags are dropped with everything inside them. Tests check a script tag, an image with `onerror` and a `javascript:` link (`center-html.test.ts`, `avalanche-page.test.tsx`).
- The parser's tag pattern caps each tag's attribute part, so a text full of unclosed quotes can't make it slow. Each text is at most 200,000 characters before parsing.
- The original forecast's link, the center's site and the zone's link must be http or https. The field reports link for CAIC is a constant in the code.
- The answer is read field by field (`toApiAvalancheForecast`): odd levels, words, days or problems make it unreadable, so the page shows its failure message rather than a rating it guessed. A forecast with no expiry time counts as expired, so no stale rating shows.
- The call has a 15-second timeout and never rejects, so a slow or failing avalanche.org never holds up or hides the weather.

## Open risks

| ID         | Risk                                                                                                                                                                                       | Severity | Status | Owner | Next step                                                                      |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ------------------------------------------------------------------------------ |
| R-MEDI-102 | Links in the center's text open any http(s) site the center names. A center account taken over could add a link to a harmful site; Medi shows it as the center wrote it, with `noreferrer` | low      | open   | Andy  | Accept: Medi quotes the center unchanged; a domain allowlist would break links |
