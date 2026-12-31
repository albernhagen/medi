# Replace the key that signs phone notifications

**Every phone and computer stops getting notifications until its owner next opens Medi on it.** Do this only if the key leaked or is lost. The first key needs no steps: a deploy made it ([ADR-0283](../architecture/adr/0283-the-deploy-makes-the-push-signing-key-once.md)), and no deploy ever replaces it.

Everything here is done in the browser, and the key is never shown.

1. Open [Google Cloud](https://console.cloud.google.com), pick Medi's project and press **Activate Cloud Shell**, the terminal icon at the top right. Paste:

   ```sh
   openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 | gcloud secrets versions add medi-push-private-key --data-file=-
   ```

   It answers `Created version [2] of the secret [medi-push-private-key].`, with the next number.

2. In GitHub, run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml) on `main` and wait until it is green. The API and the alert job (`medi-alerts`) now use the new key.
3. In [Secret Manager](https://console.cloud.google.com/security/secret-manager), open `medi-push-private-key` and destroy the old version. A leaked key is useless once devices have signed up with the new one, and each version kept costs about $0.06 a month. Never destroy or disable the newest version: the API can't start without it, and a deploy won't make another.
4. Tell everyone who uses notifications to open Medi once on each device that had them on. The page sees the new key and signs the device up again in place of the old one. Until then a test to it answers `send_failed`, and it still counts toward the 10 a person can have. A device that doesn't come back can be removed on the Alerts page.

## If the newest version was disabled or destroyed

The next deploy stops at the API and the old release keeps running, but only until it next has to start. If the version is disabled, enable it in Secret Manager and run Deploy: no phone notices. If it is destroyed, the key is gone, so follow the steps above.
