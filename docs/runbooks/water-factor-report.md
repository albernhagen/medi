# Compare raw and adjusted water by hand

Run this to see whether the adjusted forecast water is nearer to the measured water than the raw one ([what it compares](../features/water-factor-report.md)). It only reads Firestore.

1. Run it, on the emulator or on the real project:

   ```sh
   cd apps/api
   FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/waterreport -project demo-medi
   GOOGLE_OAUTH_ACCESS_TOKEN="$(gcloud auth print-access-token)" go run ./cmd/waterreport -project <project-id>
   ```

2. Read "all models" first: "Adjusted better" against "Raw better", then the two mean errors. Then check that no single model or station goes the other way.
3. Run it again a few weeks later before deciding. 14 days can be one storm.

The report lists saved locations rounded to about 1 km. Don't paste it in a public issue or pull request.

| Exit code | Meaning                                                                                                                                                                                                                 |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0         | The report was printed. "Nothing to compare" means no location has stored factors yet.                                                                                                                                  |
| 1         | Something stored could not be read. The message names it, and no report is printed. `firestore answered 401` means the token has expired (it lasts an hour); 403 means your account can't read the project's Firestore. |
| 2         | A setting is wrong. Nothing was read.                                                                                                                                                                                   |

Many "no data" lines mean the stations or the daily records have not been stored for long enough, or the station is outside the [measured water](../features/measured-water.md) range.
