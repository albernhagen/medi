# Security: Maps view

Covers the area page's Maps view and its three web routes (MEDI-811, [feature](../features/area-maps.md)): `apps/web/app/forecast/maps/` and `apps/web/lib/maps-client.ts`. The API's side: [snow map](snow-map.md) and [snow stations](snow-stations.md).

## Entry points

| Entry point                                   | Who can reach it                    | Authentication                                             | Note                                                    |
| --------------------------------------------- | ----------------------------------- | ---------------------------------------------------------- | ------------------------------------------------------- |
| `GET /forecast/maps/snow/{layer}/{z}/{x}/{y}` | Anyone who can reach the web server | Session cookie; its token goes to the API, which checks it | One of two words and three numbers in range; a PNG out  |
| `GET /forecast/maps/point`, `…/stations`      | The same                            | The same                                                   | Two numbers in range; JSON out                          |
| `mapPlacesAction` (server action)             | The same                            | The same; Next.js checks the Origin header                 | The page's own point; asks `GET /places/around`         |
| `map`, `stations` and `places` in the address | Anyone can write the link           | None needed                                                | Compared with fixed words; anything else is the default |

## Controls

- With no session a route answers 401 (or `proxy.ts` redirects to sign-in) and the API isn't asked. Input is checked before the call, and only checked words and numbers go into the API's address, so a path can't be changed to reach another route.
- The browser sees neither the API's address nor the token (ADR-0032).
- A picture is passed on only when it starts as a PNG and is at most 4 MB, as `image/png` with `nosniff`. Every field of the JSON answers is checked; links must be `https`, and a station's must be on its network's own site. Names show as text.
- Answers are `private`. Pictures are the same for every account and stay in the browser for an hour; the rest is `no-store`.
- No new outside host is added to the content security policy, and no page of another site is embedded.
- The map's tile hosts see the map area viewed, as on the [Areas map](areas-map.md). NOAA sees only Medi's server.
- The [per-user rate limit](rate-limit.md) counts every call. One opening makes at most 13 of the 140 a minute.
- Reported avalanches (MEDI-812): no new route. The view asks the Areas map's `GET /areas/avalanches`, with the same checks, and each report's words are a stranger's, drawn as plain text ([Areas map](areas-map.md)). It is asked once each time the map stops somewhere new or the range changes, and once more when the page's data is loaded again, only while the switch is on. Which records come back is the API's choice by account; the page never filters by account.
- Field reports (MEDI-813): the same route, with `include` as one of two fixed words; any other answers 400. Every field of each report is checked, its link must be `https`, and its words are a stranger's, drawn as plain text (a browser test puts tags in them). They are asked for only while their switch is on, and the API decides which records an account gets.
- `range`, `avalanches` and `reports` in the address are compared with fixed words, like the other choices. The link to the center's own list is `https` or Medi's fixed avalanche.org address.

## Open risks

None new. Moving the map asks for more pictures, which [R-MEDI-809](risks/R-MEDI-809.md) (one person can use up the day's calls to NOAA) already covers. It also asks for the avalanches again, on by default here, and the API finishes a read the browser has dropped: [R-MEDI-692](risks/R-MEDI-692.md).
