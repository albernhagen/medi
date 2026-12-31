# Security: daily forecast records

Covers the job that saves what each weather model forecast (MEDI-343, [ADR-0167](../architecture/adr/0167-daily-forecast-records.md), [feature](../features/forecast-records.md)). The Cloud Run job itself is in [prod-infra.md](prod-infra.md).

## Entry points

- **Entry point:** `forecastcheck` command (`cmd/forecastcheck`, ADR-0167)
- **Who can reach it:** A developer on their own machine (`demo-` project); in prod, a Cloud Run job started by Cloud Scheduler
- **Authn/authz:** `demo-` project: the Firestore emulator. Real project: the job's metadata server token for Firestore; no other credentials, no inbound port
- **Note:** Reads every user's saved points, without the user or the name, and saved forecasts; writes `forecastRecords`: rounded points and numbers, no user data. Calls only Firestore
