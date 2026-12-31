**Budgets and caps**

- GCP: about $10 a month for the prod project, set in Terraform, with alerts at 50%, 90% and 100%. The alerts don't stop spending.
- Claude: about $5 a month for summaries for about 10 users. The API sends at most `MEDI_ANTHROPIC_DAILYCAP` (40) requests a UTC day, retries included, counted in Firestore. No request goes out when the count can't be read.
- Open-Meteo: the free non-commercial tier while Medi is invite-only: up to 10,000 calls a day, attribution required. The API caps weighted calls at `MEDI_OPENMETEO_DAILYCAP` (default 8,000) and caches answers for an hour.
- API: at most `MEDI_RATELIMIT_PERMINUTE` (140) requests a minute per signed-in user. Each instance counts in memory and allows its share, the limit divided by `MEDI_RATELIMIT_MAXINSTANCES` (1, as prod runs one instance), so the API's maximum instances must not pass that setting (ADR-0093, ADR-0140, ADR-0172, ADR-0315).
- Email must stay on a free tier (no paid Workspace). The digest tries at most 25 sends a run by default and stops when more than 100 people are invited. The Resend sender stops at 50 emails a UTC day, digests, alerts and welcome emails together, of which at most 20 are alerts and at most 20 are welcome emails (ADR-0088, ADR-0149, ADR-0323).
- Alerts: nothing goes out from 21:00 to 06:00 in the area's time zone, and the alert check never calls Open-Meteo or Claude (ADR-0323).
- Anything that can scale or spend needs an explicit cap.

**Data rules**

- Avalanche data must keep the center's intent and follow its publish and expiry times. Suggestions appear only while the avalanche forecast is current and the ratings allow, and are never safety guidance.
- NWS and the other weather, avalanche and location providers get a User-Agent with a contact URL, never a personal email. The API won't start without it.
- Forecast text sent to Claude is untrusted. The model gets no tools, and code checks its answer.

**Code and layers**

- Business rules live in the domain layer with no framework, database, network or cloud SDK imports. Ports are owned by the domain, adapters implement them, and entry points only parse, call and render.
- The browser never calls the API. The Next.js server does.
- Every API route but `GET /health`, `GET /ping` and the four routes Claude signs in through needs a signed-in, invited user (Swagger is open only on a developer machine). `/mcp` takes its own tokens (ADR-0333).
- Change a schema or port first, then every adapter and fake, with their tests in the same PR.

**Process**

- `pnpm lint && pnpm typecheck && pnpm test && pnpm build` (and `make test`, `make lint` for the API) must pass. Domain logic gets unit tests with no network, real clock or shared state.
- GCP resources are managed only in Terraform, applied by hand by Andy. Agents never apply it.
- The repo is treated as public: no secrets, tokens, personal emails, `*.tfvars`, `.env*` or Terraform state.
- A change to the stack, a layer rule, a trust boundary or the data model needs a new ADR.
- GitHub Actions are pinned to commit SHAs, never use `pull_request_target`, and get the fewest permissions that work.

**Quality bar:** best in class, clean and usable. The UI follows `design.md` and must work on a 360 px screen without scrolling sideways.
