# Security: summary input bundle

Covers `apps/api/internal/summary` (MEDI-180, [ADR-0074](../architecture/adr/0074-summary-input-bundle.md)). It adds no route, credential or outside call: it reads the weather and avalanche services Medi already has. Its output will be the input to the AI summary, the trust boundary threat model risk R1 names.

| ID           | Risk                                                                                        | Control                                                                                                                                                                                                           |
| ------------ | ------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-180   | Forecast, discussion or report text tries to steer the AI summary                           | Every free text is reduced to plain text with control characters removed, marked `untrusted` and cut at its limit. The summary step must still give the model no tools and treat its output as display text (R1). |
| R-MEDI-180-2 | A shared summary leaks CAIC's Regional Discussion, which is for one account only (ADR-0068) | The package has no port for it and imports no CAIC adapter; a test fails if any file does. The bundle holds no user, email or area name, so it is safe to share across accounts by its share key.                 |

A source's error text never enters the bundle: each failure becomes one of a fixed set of reasons, so URLs or response bodies in errors don't reach the model.
