# Security: phone notifications

Covers the devices people sign up, the calls to browser makers' push servers and the key that signs them (`apps/api/internal/push`, `apps/api/cmd/api/push.go`; MEDI-583, [ADR-0251](../architecture/adr/0251-web-push-notifications.md)), and the web portal's switch and service worker (`apps/web/app/notifications`, `apps/web/public/sw.js`; MEDI-588, [ADR-0303](../architecture/adr/0303-service-worker-for-phone-notifications.md)).

## Entry points

| Entry point                                                                                                             | Who can reach it                     | Authn/authz                                                                        | Note                                                                                  |
| ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------ | ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `GET /push/key`, `GET /push/devices`, `POST /push/devices`, `DELETE /push/devices/{id}`, `POST /push/devices/{id}/test` | Invited, signed-in users             | Sign-in; the user ID comes only from the token                                     | The caller's own devices only; bodies up to 4 KB; tests limited to 3 a minute         |
| Outbound: push servers of Apple, Google, Mozilla and Microsoft                                                          | The API, and the alert check         | A token signed with `MEDI_PUSH_PRIVATEKEY`, for one server only, good for 12 hours | The address comes from a browser; 10-second timeout; only the answer's status is read |
| `GET /sw.js` (web server)                                                                                               | Anyone                               | None                                                                               | The service worker's script: a fixed file, no input, no data                          |
| Server actions to load, add, remove and test a device                                                                   | Anyone who can reach the web site    | `medi_session` cookie, sent to the API's routes; Next.js checks the `Origin`       | Ids must be 64 hex characters before they join a URL; other fields are capped         |
| The device id in the sign-out form                                                                                      | Anyone who can reach the web site    | The same                                                                           | Removes only the signed-in person's own device                                        |
| A push message, in the service worker                                                                                   | Whoever has the key and the device's | Encrypted for the device and signed by Medi's key                                  | A tap opens only an address on Medi's own origin, else Areas                          |

## Credentials

- **`MEDI_PUSH_PRIVATEKEY`**, a P-256 private key. The API reads it once at start and never makes, stores, logs or returns it. An unreadable key stops the start with an error that names only the setting. Whoever has the key and a device's endpoint and keys can send that device a notification as Medi.
- **In prod the key is the secret `medi-push-private-key`** in Secret Manager ([ADR-0283](../architecture/adr/0283-the-deploy-makes-the-push-signing-key-once.md)). Only the accounts of the API, the alert job (`medi-alerts`) and the digest job have the right to read it. The alert job signs [alerts](avalanche-alerts.md) with it (MEDI-590). The digest job no longer uses it; a later change takes its right away ([ADR-0337](../architecture/adr/0337-alert-check-every-30-minutes.md)). Whoever owns the project can read any secret: Andy, and `medi-tf-apply`, which runs Terraform after his approval.
- **The first deploy makes it** and holds it in memory only: never in a file, a log, a command line or the Terraform state. `medi-deploy`, the account deploys run as, can add a version and see which exist, but not read one.
- **Each device's endpoint and two keys**, in Firestore. An endpoint is a secret address: whoever has it can call it. No route returns one.

## Mitigations in place

- **A hostile address can't make the API call somewhere else.** An endpoint must be https with no port or user name, at `web.push.apple.com`, `fcm.googleapis.com`, `updates.push.services.mozilla.com` or a host under `notify.windows.com`. It is checked when saved and again before every send. Redirects are not followed.
- **Deploys never replace the key.** `infra/prod/deploy-push-key.sh` adds one only when Secret Manager answers that there is no version, disabled and destroyed ones included. When it can't tell, it adds none and warns. Replacing it on purpose: [runbook](../runbooks/replace-push-key.md).
- **Nothing secret in logs or answers.** Errors from Go's HTTP client name the address, so the adapter replaces them with its own text. Tests run every route and search the log and the answers for the endpoint, the device's keys and the private key.
- **Only the device can read a notification.** Push servers see the address, the time, the size and Medi's public address, not the text (RFC 8291).
- **Only invited people.** The sender asks the invite list before each send, with no remembered answer. If the list can't be read, nothing is sent.
- **Caps.** 10 devices a person, checked in a transaction. 200 notifications a person a UTC day, counted in Firestore before the send. If the count fails, nothing is sent.
- **No personal email leaves Medi.** The contact push servers get is `MEDI_PUBLIC_URL`.
- **Browsers can't read the devices.** `firestore.rules` refuse every client.
- **No notification stays on the device.** The part of the service worker that shows them stores nothing: `service-worker.test.ts` runs the real script with no store or network to use. The pages the same worker keeps in the installed app are in [install-as-app.md](install-as-app.md). A browser test checks that a browser tab with notifications on keeps none.
- **A notification can't open another site.** The worker compares the parsed address with its own origin. iOS 18.4 and later opens the address itself, and the API builds that one from `MEDI_PUBLIC_URL`.
- **One person's notifications don't follow the next.** Sign-out removes the device from the API and ends the sign-up in the browser; either alone is enough. If someone else signs in without that, the first page they open ends the old sign-up. Turning on always makes a new one, so two people never share an endpoint.
- **No one is signed up without asking.** A page makes a new sign-up by itself only for the account that turned it on in that browser, and only while permission is granted.
- **What the browser keeps** is `medi-notifications` in localStorage: the device's id and a hash of the user id. Neither reaches the device or signs anyone in.

## Open risks

[R-MEDI-588](risks/R-MEDI-588.md) covers a session that ends without Sign out.

| ID           | Risk                                                                                                                                                                        | Severity | Status    | Owner | Mitigation / next step                                                                                                                              |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-583   | Two people who sign in on one browser and both sign it up share its endpoint, so one can see the other's notifications                                                      | low      | mitigated | Andy  | Turning on makes a new endpoint, and sign-out or the next account ends the old one (MEDI-588)                                                       |
| R-MEDI-583-2 | A leaked signing key, together with a copy of the devices, lets someone send notifications as Medi                                                                          | low      | open      | Andy  | The key is in Secret Manager and the devices in Firestore. [Replace the key](../runbooks/replace-push-key.md): that makes every old sign-up useless |
| R-MEDI-583-3 | The tests use a fake push server, because the build can't reach a real one or a phone. A server that wants something more shows as `send_failed` with its status in the log | low      | open      | Andy  | Send a test to a real iPhone and an Android phone after the deploy, with the steps in [the feature's page](../features/phone-notifications.md)      |
| R-MEDI-600   | Google may list a new version late. A second deploy within minutes of the first could then see none and make another key, which ends the sign-ups made in between           | low      | accepted  | Andy  | Deploys run one at a time, and a good one takes over 10 minutes. It can happen only right after the first key, when few devices have signed up      |
