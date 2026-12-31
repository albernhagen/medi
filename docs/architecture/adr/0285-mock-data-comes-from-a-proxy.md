---
title: Made-up test data comes from a proxy beside Medi, not from a mock mode in it
status: proposed
date: 2026-12-31
---

# ADR-0285: Made-up test data comes from a proxy beside Medi, not from a mock mode in it

## Context

Andy wants every feature testable with made-up data at any time (MEDI-669). The local stack already replaces sign-in, the database and email. Forecasts still came from about 20 live services, and the parts that use Claude, Gemini and YouTube stayed off without keys. A test could not choose the weather, a missing video or a failing service.

## Decision

- **A test tool answers for the outside services: `apps/api/cmd/mockproviders`, an HTTPS proxy.** The API and the jobs send every outside call through Go's default transport, which obeys `HTTPS_PROXY`. `compose.mock.yaml` sets that and `SSL_CERT_FILE`, and the normal binaries talk to the tool.
- **The product gets no mock, bypass or test-user setting.** There is nothing in it that could be switched on in production. The rules that keep the emulators local are unchanged.
- **The tool never connects out.** A host or path with no stand-in answers 502 and is listed, so a gap shows up and is never filled by a live service.
- **Its certificate authority lives for one run.** The key stays in memory. Only services given its certificate trust it.
- **Test accounts come from `apps/api/cmd/mockseed`,** through Medi's own stores. It refuses a project that is not `demo-` and an emulator that is not local.
- **Both have their own image.** The production image's build context leaves out their source.
- **A Go test compares the hosts in `internal/providers` with the tool's list,** so a new source can't be added without a stand-in.
- **Ratings and texts are made up, never recorded ones.** A real center's old danger rating with today's date could be taken for a current one. Outlines, names and IDs come from the recorded files.

## Alternatives considered

- **A mock mode in the app,** such as a setting that swaps in fake clients. It would skip the real clients, so a wrong address, header or decoder would not show, and a wrong setting in production could show made-up danger ratings.
- **A setting for each service's address.** About 20 new settings, each one a way to point production somewhere else.
- **Recording and replaying live answers.** Recordings go stale, hold real people's words, and can't show a chosen case.
- **The browser tests' stand-in for Medi's API** ([browser-tests.md](../../features/browser-tests.md)). It is one layer up: the Go API, the email and the jobs don't run there. It stays for the screens.

## Consequences

- The tool has to follow each service's format. The host test, the tests that run Medi's services against it, and CI's `compose-smoke` job show when it falls behind. A service that changes its live format still needs the integration tests.
- Claude's answers are picked by comparing the system prompt with the one in Medi's own packages. A third use of Claude needs a third answer.
- A client that stops using Go's default transport would miss the proxy. In the stack its call then fails, because it trusts only the tool's certificate.
- CI's `compose-smoke` job builds one more image and starts a second stack, a few minutes more on each PR.
