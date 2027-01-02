# Compare AI summary models by hand

Use `cmd/summarize` to judge the AI conditions summary on real days before users see it (MEDI-182). Each run sends one Claude request, two on a retry; a run allows no more than two. Runs need no Firestore and are not in the API's daily count. Without Firestore they have no public avalanche reports, so a Canadian point's summary has no "observations" here.

1. Set the environment (the key comes from your password manager; never paste it in a file in the repo):

   ```sh
   cd apps/api
   export MEDI_APP_USERAGENT="medi-local (+https://example.org/contact)"
   export MEDI_ANTHROPIC_APIKEY=...
   ```

2. Each morning for 3 days, after the avalanche center publishes, run each model on the same point:

   ```sh
   go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-haiku-5-5
   go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-sonnet-5-5
   ```

3. Check each against the center's forecast and the NWS discussion: no added places or history, the rating not softened, both numbers when models and discussion disagree, gaps that name what is missing or expires today. Note the token counts for cost.
4. Exit 1 with "no summary" means the answer failed the check; the reason is on stderr. Repeated failures for one model are a reason not to pick it.

See [the feature](../features/ai-summary.md).
