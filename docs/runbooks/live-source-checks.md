# Live source checks

The workflow "Live sources" calls the real services Medi reads every Monday at 15:23 UTC ([what it checks](../features/live-source-checks.md)).

## A weekly run failed

1. Open the run. Its summary names the sources that failed twice and how many requests each host got.
2. In the log, open the group of a source's second attempt. It has the failed test's message.
   - **A timeout or a 5xx status:** the service was down. Run the workflow again later: Actions, "Live sources", "Run workflow" on `main`, box unticked.
   - **"none of the … has a usable …", or a field is empty:** the source changed its answer. Open a bug ticket with the source, the field and the run's link.
   - **"the run's request cap is reached":** the tests send more than they did. Find out why before you raise the cap in `.github/workflows/live-sources.yml`.

## Refresh the recorded samples

1. On GitHub, open Actions, then "Live sources", then "Run workflow" on `main`. Tick "Record the test samples again and open a PR".
2. When the run finishes, its summary links the draft PR. If the run failed, its log names the sources that could not be recorded; the PR has the others.
3. Close and reopen the PR to start CI. The workflow's token doesn't start it.
4. Update the tests that fail because they name a value from an old sample. For Colorado's two avalanche history samples, follow `apps/api/internal/avalanchehistory/sources/samples/README.md`. To leave a sample out, restore its file from `main`.
5. Read the diff. The files hold public answers only: no secret, and nothing from the Colorado Avalanche Information Center's (CAIC's) own site. Then mark the PR ready.

If no PR could be opened, download the artifact `live-samples`, run `git apply live-samples.patch` at the repo root and open a PR. To let the workflow open PRs, turn on "Allow GitHub Actions to create and approve pull requests" in the repo's Actions settings.

Some samples depend on the day:

- **A US avalanche warning:** start the refresh while avalanche.org shows one. It is saved as `apps/api/internal/avalanche/testdata/nac_warning_response.json`. Without a warning, that sample isn't touched.
- **A clock change:** the Open-Meteo forecast sample covers 16 days from the run, so start it in the two weeks before the clocks change.

## Run them from a computer

From `apps/api`, without caps:

```sh
go test -tags integration -run Integration ./internal/providers/eccc/    # one source
go test -tags integration -run TestCaptureSnapshots/photon ./cmd/snapshot/ # one sample
```
