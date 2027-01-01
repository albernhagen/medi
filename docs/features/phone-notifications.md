# Phone notifications

Medi can send a notification to a phone or computer whose owner turned them on (MEDI-583, MEDI-588, [ADR-0251](../architecture/adr/0251-web-push-notifications.md), [ADR-0303](../architecture/adr/0303-service-worker-for-phone-notifications.md)). What it sends: a test message, [avalanche alerts and the morning summary](avalanche-alerts.md). Security: [phone-notifications.md](../security/phone-notifications.md).

One in, one out: "This device" is a new setting on the Alerts page. It replaces that page's line saying phone notifications are coming. No screen, navigation link or API route is added.

## Product

Notifications work on iPhone and iPad (iOS 16.4 or later, with Medi on the home screen), Android and desktop browsers.

### Turn them on

"This device" is at the top of the [Alerts page](notifications-page.md). What it shows depends on the device:

| The device                                   | What it shows                                                                         |
| -------------------------------------------- | ------------------------------------------------------------------------------------- |
| Can have them, off                           | **Turn on notifications**. The browser asks for permission only after this tap        |
| On                                           | "Notifications are on for this device" and **Send a test**                            |
| iPhone or iPad, in a browser                 | The steps to add Medi to the home screen, open it there and turn them on. No button   |
| iPhone or iPad before iOS 16.4               | That it needs iOS 16.4 or later, and where to update                                  |
| Permission refused                           | Where to allow it: the iPhone's or Android's settings, or the browser's site settings |
| A browser without support, or private window | Which browsers work                                                                   |
| Medi's server has no signing key             | That phone notifications aren't set up yet                                            |

- **The list** under it has each of the person's devices with its label, such as "iPhone" or "Chrome on Mac", the date it was added and **Remove**, which asks first. Removing this device also turns notifications off here.
- **Tapping a notification** opens Medi at the page it is about, or brings forward a window already there. Signed out, it opens sign-in and then that page. An address outside Medi opens Areas instead.
- **Browsers drop a sign-up at times.** Medi checks it on each page load where notifications are on, and makes a new one if needed.
- **A device removed from another one stays off** until someone turns it on there again.
- **Signing out** turns notifications off on that device first. If that fails, the person is signed out all the same.
- **With no device on,** the Phone checkboxes say to turn on notifications on a phone first. They can still be chosen.

### Check it on an iPhone

A build can't reach a real phone or push server. After the deploy, on an iPhone with iOS 16.4 or later:

1. In Safari, sign in and open Alerts. "This device" shows the steps to add Medi to the home screen, and no button.
2. Follow them. Open Medi from its icon, sign in, open Alerts and press **Turn on notifications**. The iPhone asks; press **Allow**. "iPhone (this device)" is in the list.
3. Press **Send a test** and lock the phone. "Notifications work on this device." shows. Tap it: Medi opens on Areas.
4. In the iPhone's Settings, open Notifications, then Medi, and turn off Allow Notifications. Open Alerts in Medi again: it says where to allow them. Turn them back on.
5. On a computer, open Alerts: the iPhone is in the list. Leave that page open.
6. On the iPhone, sign out of Medi. Reload Alerts on the computer: the iPhone is gone.
7. If you have an Android phone, do steps 2 and 3 there in Chrome, without adding Medi to the home screen.

### API routes

Every route needs a sign-in and works only on the caller's own devices.

| Route                          | What it does                                                                                                                                         |
| ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /push/key`                | Returns `publicKey`, which the browser needs to sign up                                                                                              |
| `POST /push/devices`           | Adds a device: the browser's `PushSubscription` (`endpoint`, `keys.p256dh`, `keys.auth`) and a `label` of 1 to 40 characters, such as "iPhone"       |
| `GET /push/devices`            | Lists the devices, oldest first: `id`, `label`, `createdAt` and `lastSuccessAt`. It never returns an endpoint or a key                               |
| `DELETE /push/devices/{id}`    | Removes a device                                                                                                                                     |
| `POST /push/devices/{id}/test` | Sends "Notifications work on this device." 204 means the push server took it, not that the phone has shown it. Pressing the notification opens Areas |

- A device's `id` is the hex SHA-256 of its endpoint, so a page can tell which one it runs on. Adding the same device again replaces its keys and label.
- Limits: 10 devices a person, 3 tests a minute and 200 notifications a day (UTC).
- Someone taken off the invite list gets no notifications.

| Answer                                                    | When                                                                                                 |
| --------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| 400 `invalid_endpoint`, `invalid_keys` or `invalid_label` | The device can't be used. Only Apple's, Google's, Mozilla's and Microsoft's push servers are allowed |
| 404 `not_found`                                           | The caller has no such device                                                                        |
| 409 `device_limit`                                        | The caller has 10 devices already                                                                    |
| 410 `device_gone`                                         | The push server said the device no longer takes notifications. Medi deleted it                       |
| 429 `rate_limited` or `daily_limit`                       | Too many tests in a minute, or the day's 200 are used                                                |
| 502 `send_failed`                                         | The push server refused the notification or couldn't be reached                                      |
| 503 `not_configured`                                      | This API has no signing key                                                                          |
| 503 `push_unavailable`                                    | Medi's own data couldn't be read                                                                     |

## Architecture

### Web portal

In `apps/web`:

- `public/sw.js` is the service worker, the script the browser runs when a push comes. It shows the message and opens its page on a tap. The same script keeps the installed app's last pages ([offline-pages.md](offline-pages.md)); the two parts share nothing. It answers without a session (`OPEN_PATHS` in `app/sign-in/session.ts`), or its updates would fail.
- `app/notifications/devices.ts` has the rules with no browser or network: the `DevicesSource` port, what a device can do (`deviceState`), its label and every sentence. `lib/medi-api-client.ts` implements the port.
- `app/notifications/this-device.ts` is the browser side: permission, service worker, push sign-up, and the mark `medi-notifications` in localStorage, which holds the device's id and a hash of the account that turned it on. ADR-0303 has what each mismatch means.
- `app/notifications/device-actions.ts` has the server actions. The browser never calls the API.
- `app/notifications/devices-section.tsx` draws "This device" and tells the area list whether any device is on. It asks for the devices from the browser each time the page shows, so the list is right after Back too.
- `app/notifications/keep-device.tsx`, in the root layout, runs the same check on every other signed-in page load. Without the mark it asks the server nothing.
- `app/sign-in/sign-out-form.tsx` sends the device's id with the sign-out and ends the browser's own sign-up. `signOutFlow` in `flow.ts` removes the device, waiting at most 3 seconds, then ends the session.
- Tests: `devices.test.ts` (the rules), `devices-section.test.tsx` (turning on, the list, the check and sign-out, on a stand-in browser and API), `service-worker.test.ts` (the real script), `lib/devices-client.test.ts` (the routes), `sign-in.test.tsx` (sign-out), and `e2e/notifications.spec.ts` in the [browser tests](browser-tests.md).

### API

- `apps/api/internal/push` holds the rules and two ports: `Store` for the devices and the daily count, and `Pusher` for sending.
- `internal/push/firestoredevices` keeps devices in `users/{uid}/devices` and counts in `users/{uid}/pushSends` ([data.md](../architecture/data.md)).
- `internal/push/webpush` encrypts the message so that only the device can read it, signs the request and posts it to the device's push server. It waits at most 10 seconds. The push server keeps a test for 5 minutes if the device is offline.
- `internal/push/pushtest` has the fakes, and the contract test that both stores pass.

Each send asks the invite list, reads the device, counts the notification, then calls the push server. A failure at any step stops it there.

## Settings

| Setting                | Value                                                                                                                                      |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `MEDI_PUSH_PRIVATEKEY` | A P-256 private key in PEM (PKCS#8 or SEC 1). Empty: the API logs one warning and the routes answer 503. Unreadable: the API doesn't start |
| `MEDI_PUBLIC_URL`      | Medi's https address. Required with a key: a notification opens it, and push servers get it as Medi's contact                              |

In production the first deploy makes the key and keeps it in Secret Manager, for the API and the alert job (`medi-alerts`) ([ADR-0283](../architecture/adr/0283-the-deploy-makes-the-push-signing-key-once.md), [ADR-0337](../architecture/adr/0337-alert-check-every-30-minutes.md)). The digest job cannot read it. Later deploys leave it alone. [Replacing it](../runbooks/replace-push-key.md) stops notifications to each device until its owner next opens Medi there.

## Try it locally

The local stack (project `demo-medi`) starts with notifications off. To turn them on, make a throwaway key, never the real one, and start the stack from the same shell:

```sh
export MEDI_PUSH_PRIVATEKEY="$(openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256)"
export MEDI_PUBLIC_URL=https://medi.example.com
docker compose up --build
```

The address must be https, because Apple and Mozilla refuse any other contact. Locally a pressed notification opens Areas on `localhost`, because the address in it is another site's. An iPhone shows the notification itself and opens that address. Keep the same key while you test: devices that signed up with one key can't be reached with another.
