# Avalanche Canada forecasts

A point in a Canadian avalanche zone, such as Rogers Pass or Whistler, gets its Avalanche Canada, Parks Canada, Kananaskis or Avalanche Québec forecast in full on the forecast page (MEDI-76). It comes through the same `GET /avalanche/forecast` route as a US forecast ([avalanche forecast](avalanche-forecast.md)).

## Product

- The page shows the same parts as a US forecast: danger by band for every day the center gives, the problems with their likelihood, size and aspects, the highlights, and the full avalanche, snowpack and weather summaries. It adds the terrain and travel advice, the forecaster's confidence and, above the ratings, any special public avalanche warning.
- Ratings keep the center's words ("3 - Considerable") and band names ("Alpine", "Treeline", "Below Treeline"). Early season, no rating and any value Medi doesn't know (such as "Spring") show their own words and never get a danger colour. One day can mix them.
- The first day the forecast rates is the large one, headed with its name ("Danger for Saturday"). Centers issue at about 4 PM for the next three days, so in the evening that is tomorrow.
- A forecast that has expired shows only "No new avalanche forecast since {day}" with the link to the center. A forecast still valid whose rated days have all passed shows "No rating for today" with the center's message, or points to its highlights below, never an old day's rating.
- The page credits Avalanche Canada with a link to avalanche.ca, and the issuing agency (its data sharing policy asks for both). Photos stay out: the page links to the original for them.
- A point covered by both sources gets the forecast of its own country, with a link to the other. A point that no source covers, such as Calgary, says there is no avalanche forecast zone there. When Avalanche Canada fails, the avalanche section says the forecast couldn't be loaded and the rest of the page works.

## Architecture

- `apps/api/internal/providers/avcan` calls `GET https://api.avalanche.ca/forecasts/en/products/point?lat=&long=` with no key, a 15-second timeout and a 2 MB body cap. Any status but 200 (401 and 403 included) is a logged failure. A blank `id` means the point is not covered.
- `apps/api/internal/avalanche` decides the country from the point's offline time zone, asks Avalanche Canada for Canadian points only, and maps the answer (`mapping_canada.go`): `alp`, `tln` and `btl` to the upper, middle and lower bands; each day's date in the forecast's own time zone; HTML through the same sanitizer as avalanche.org's text. Answers are cached per point for 15 minutes, never past expiry, at most 1,024 points.
- The response adds `source`, `bandNames`, `confidence`, `travelAdvice`, `summaries`, `notices`, `message` and `otherForecast`; each day adds `date` and `label` and may be `later`; each band adds `display` and may be `earlySeason` or `unknown`; each problem may have `likelihoodText`. Zone ids are text.
- Decision: [ADR-0064](../architecture/adr/0064-avalanche-canada-second-avalanche-source.md). Security: [Avalanche Canada](../security/avalanche-canada.md).
