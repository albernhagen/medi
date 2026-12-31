---
title: Phone notifications by Web Push, with the signing key in Secret Manager
status: proposed
date: 2026-12-31
---

# ADR-0251: Phone notifications by Web Push, with the signing key in Secret Manager

## Context

Medi needs to reach a phone or computer when its page isn't open (MEDI-583). That adds a data store (each person's devices), outgoing calls to addresses a browser sends us, and a private key that proves a notification came from Medi.

## Decision

- **Web Push, the browsers' own standard.** It is free, needs no account, and works on iPhone (iOS 16.4 or later, with Medi on the home screen), Android and desktop. The message is Declarative Web Push JSON, which Safari on iOS 18.4 and later shows without our code; other browsers' service workers read the same JSON.
- **Our own adapter on Go's standard library**, about 250 lines: encryption (RFC 8291) and signing (VAPID, RFC 8292). A test checks it against RFC 8291's published example.
- **The signing key is in Secret Manager** (Andy's decision, 2026-12-30). The API reads it from `MEDI_PUSH_PRIVATEKEY`, a P-256 private key in PEM, and works the public key out from it. It never makes, stores or writes a key.
- **No key, no notifications, but a working API.** With the setting empty the API logs one warning and the notification routes answer 503 `not_configured`. A key it can't read stops the start with an error that names only the setting. So does a key without an https `MEDI_PUBLIC_URL`, because push servers ask for a contact address and Medi gives that one, never a person's email.
- **Only known push servers are called:** Apple's, Google's, Mozilla's and Microsoft's, over https with no port in the address and no redirect followed. The address is checked when saved and again before each send.
- **Devices are `users/{uid}/devices/{SHA-256 of the endpoint}`**, at most 10 a person. A device is deleted when its push server answers 404 or 410.
- **At most 200 notifications a person a day**, counted in Firestore before each send. If the count or the invite list can't be read, nothing is sent. The sender asks the invite list each time, without the sign-in check's 60-second memory.

## Alternatives

- **The key in Firestore, made by the API on first start:** no Terraform step, but the key would sit beside user data, readable by anything that reads the database.
- **`github.com/SherClockHolmes/webpush-go`:** less code of ours, but a dependency on the path that holds the private key, for what the standard library already has.
- **Firebase Cloud Messaging:** needs Firebase's script in the browser, and still uses Web Push underneath on iPhone.
- **Text messages:** cost money for each one.

## Consequences

- Changing the key signs every device out of notifications: each one signed up with the old public key and must sign up again.
- A browser maker that moves its push servers to a new host needs a change to the list in `internal/push`.
- Devices of someone taken off the invite list stay stored, like their areas, but get nothing.
- Notifications don't replace the daily email, which holds more than a notification can.
