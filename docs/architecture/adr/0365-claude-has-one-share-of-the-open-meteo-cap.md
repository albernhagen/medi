---
title: Claude's tools share the page's forecast answers and spend from one quarter of the Open-Meteo cap
status: proposed
date: 2027-01-01
---

# ADR-0365: Claude's tools share the page's forecast answers and spend from one quarter of the Open-Meteo cap

Adds to [ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md) (saved Open-Meteo answers and the API's daily count) and [ADR-0333](0333-mcp-sign-in-for-claude.md) (Claude's connection).

## Context

MEDI-832 lets Claude ask Medi for forecasts and snow chances. Open-Meteo's free tier allows 10,000 weighted calls a day, and the API stops itself at 8,000. A forecast nobody has asked for lately costs about 10 of them, and a place's chances about 64 more. One question to Claude can name ten places, so a few chats could use up the day for everyone who opens the site. The numbers must also be the ones on the site.

## Decision

- **One share for every tool.** `weather.MCPShare` is a quarter of the API's cap, 2,000 of 8,000. The API builds it once and keeps it in `App.claude` (`claudeWeather` in `cmd/api/mcptools_weather.go`), with a location, a forecast and a chances service that spend from it. A later tool that can call Open-Meteo uses these, or gives its own client `App.claude.budget`.
- **Counted in Firestore.** The share's count is in `mcpOpenMeteoCalls/{YYYY-MM-DD}`, next to the API's whole count. Cloud Run stops the API when nobody uses it, so a count in memory alone would start again at zero many times a day.
- **The page's own caches.** `CachingClient.SpendingFrom` gives a second client over the same answers in memory and in Firestore, with another budget. What a page fetched costs Claude nothing, and the other way round. There is no second cache in memory, where a decoded ensemble answer takes several MB of the API's 512.
- **A refusal is Claude's alone.** When a page waits for a call that Claude's share then refuses, the page makes its own. The fallback elevation works the same way: Claude's location service reads the page's answers and never adds a failure to them.
- **Ensembles stay within their half.** Claude's ensemble calls spend from its share and also count in the ensembles' half of the cap ([ADR-0052](0052-ensemble-probabilities.md)), so the page's and Claude's together leave the forecast the other half. `DailyBudget.AlsoWithin` does this and charges the API's cap once. A later tool with its own ensemble client must do the same.
- **The page's rules in Go.** The forecast page adds its day cards up in the browser. `internal/weather/daily_consensus.go` has the same rules for Claude. A test compares them with the sums done from `GET /weather/forecast`, and the web's and the API's sky word tests read one shared file of cases.

## Alternatives

- **A share in memory only, like the Areas page's.** Simpler, but each API instance and restart would get its own quarter.
- **Separate caches for Claude.** Easier to keep apart, but it doubles the memory and misses answers that are only in the page's.
- **Spend from the whole cap.** No limit to explain, and a long chat could stop the site's forecasts.
- **A route that returns the day cards, used by the page and Claude.** One copy of the rules, but it changes the site, which MEDI-832 rules out.

## Consequences

- Claude gets about 180 new forecasts a day, or chances for about 25 new places. Past that it gets what was saved in the last 12 hours, and a reason for the rest.
- Claude's chances use part of the ensembles' half, so on a busy day the page's chances run out sooner. Claude gets no new chances once the page has used the half.
- The shares now add up to more than the cap: ensembles 4,000, the Areas page 2,000, Claude 2,000 and forecast scores 800. On a day all four are used up, the forecast page is refused too. That was already close before (6,800 of 8,000), and has not been seen.
- Each Open-Meteo call for Claude makes one more Firestore transaction. Four places are looked up at a time, so that these writes don't get in each other's way.
- The memory cache holds 20 points, so a question about ten places can push out ten a page used. The page then reads them from Firestore, with no Open-Meteo call.
- A change to a day card's rule needs the same change in Go.
