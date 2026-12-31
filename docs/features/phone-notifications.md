# Phone notifications

Medi can send a notification to a phone or computer that signed up for it (MEDI-583, [ADR-0251](../architecture/adr/0251-web-push-notifications.md)). This is the API side, and the only notification so far is a test message. Security: [phone-notifications.md](../security/phone-notifications.md).

## Product

There is no page for it yet. The routes below are for the web portal, which will add the button and the service worker. Notifications work on iPhone (iOS 16.4 or later, with Medi on the home screen), Android and desktop browsers.

Every route needs a sign-in and works only on the caller's own devices.

| Route                          | What it does                                                                                                                                        |
| ------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /push/key`                | Returns `publicKey`, which the browser needs to sign up                                                                                             |
| `POST /push/devices`           | Adds a device: the browser's `PushSubscription` (`endpoint`, `keys.p256dh`, `keys.auth`) and a `label` of 1 to 40 characters, such as "iPhone"      |
| `GET /push/devices`            | Lists the devices, oldest first: `id`, `label`, `createdAt` and `lastSuccessAt`. It never returns an endpoint or a key                              |
| `DELETE /push/devices/{id}`    | Removes a device                                                                                                                                    |
| `POST /push/devices/{id}/test` | Sends "Notifications work on this device." 204 means the push server took it, not that the phone has shown it. Pressing the notification opens Medi |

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

In production the first deploy makes the key and keeps it in Secret Manager, for the API and the digest job ([ADR-0283](../architecture/adr/0283-the-deploy-makes-the-push-signing-key-once.md)). Later deploys leave it alone. [Replacing it](../runbooks/replace-push-key.md) signs every device out of notifications.

## Try it locally

The local stack (project `demo-medi`) starts with notifications off. To turn them on, make a throwaway key, never the real one, and start the stack from the same shell:

```sh
export MEDI_PUSH_PRIVATEKEY="$(openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256)"
export MEDI_PUBLIC_URL=https://medi.example.com
docker compose up --build
```

The address must be https, because Apple and Mozilla refuse any other contact. Locally a pressed notification opens that address, not `localhost`. Keep the same key while you test: devices that signed up with one key can't be reached with another.
