---
title: Test Medi with made-up data through a proxy, not a mock mode in the app
status: proposed
date: 2026-12-31
---

# ADR-0259: Test Medi with made-up data through a proxy, not a mock mode in the app

## Context

Every feature should be testable at any time with made-up data: no keys, no internet, no real account (MEDI-669). The local stack ([ADR-0034](0034-local-firebase-emulators-and-mailpit.md)) already replaces sign-in, the database and email. The forecasts still come from about 20 live services, and the parts that need a Claude, Gemini or YouTube key stay off.

The API and the jobs call those services through Go's default HTTP transport, which reads its proxy from `HTTPS_PROXY` and, on Linux, its trusted certificates from `SSL_CERT_FILE`.

## Decision

- **A proxy that answers, `apps/api/cmd/mockproviders`.** The unchanged binaries send it their outside calls. It finishes TLS as the asked-for host, with a certificate from an authority it makes in memory at start, and answers from code. It never connects out. A request with no stand-in gets 502 and is listed.
- **No mock setting in the product.** The API, the web app and the jobs gain no flag, test user or bypass. Sign-in keeps using the Auth emulator and its guards ([ADR-0059](0059-sign-in-session-and-get-me.md)).
- **Answers are made from the request,** dated now, from the asked variables, models, days and time zone. Only the avalanche zone outlines come from recorded files in `apps/api/internal/avalanche/testdata`.
- **An override file, `compose.mock.yaml`,** adds the proxy and a command, `cmd/mockseed`, that makes the test people. Both tools are built into an image of their own.
- **Tests keep it complete.** One fails when a provider's host has no stand-in. Another builds the real API and jobs, runs them against the proxy and fails on any request it could not answer.

## Consequences

- What runs in a test is what ships: the clients, their limits, caches and error handling are all used.
- Each new source needs a stand-in in the same PR.
- The stand-ins are about 2,300 lines of Go to keep. They follow the shapes the clients read, not everything the real services send.
- It works only for Go programs that use the default transport. The web server makes no outside call locally, so it needs nothing.
- Outside Docker it works on Linux only, because Go ignores `SSL_CERT_FILE` on a Mac.

## Alternatives considered

- **A mock mode in the API** (a setting that swaps the providers for fakes). Simpler to write, but it would ship to production, where a wrong setting would show made-up avalanche danger. It would also skip the clients.
- **A base address setting for each service,** pointed at a local server. That is about 20 new settings, each one a way to send production somewhere else.
- **Recording real answers and replaying them.** The answers go stale, fit only the recorded points, and could hold text that must not be in a public repo, such as a real transcript.
- **An existing tool such as WireMock or mitmproxy.** Neither can work out Open-Meteo's or the snow stations' answers from the request without the same code written as a plug-in, and each adds an image to trust.
