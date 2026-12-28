From the architecture overview:

- How long should the email wait for a late avalanche forecast before sending without it? It waits until 07:30 America/Denver for now, to be tuned by testing.
- How should ride/avoid suggestions be labeled so they read as suggestions, not safety guidance, and keep the center forecast's intent? The current label is "Suggestion, not safety guidance", with a link to the center's forecast.
- How does Open-Meteo count ensemble members toward the daily limit? Medi counts each member column as a model until a measured request shows otherwise (ADR-0052).
- After CAIC, Bridger-Teton and Avalanche Canada (Rogers Pass), which avalanche centers come next, and in what order?

From the threat model's open risks and gaps found in the docs:

- Does Open-Meteo refuse calls from Cloud Run's shared addresses? It counts calls per IP address, so this is tested early in the first deploy.
- The API has a per-user rate limit, but no per-client limit before sign-in (R3). USGS and Nominatim answers still need size caps (R6).
- The Open-Meteo call count and the per-user rate limit are kept in memory, so they reset on restart and are not shared across instances. That holds only while the API runs as one instance.
- Real Google sign-in and live Firestore have never been tested, only their emulators.
- Should the invite list move off its own Firestore client, to the shared `internal/firestorerest` client or Google's Go client (MEDI-147)?
