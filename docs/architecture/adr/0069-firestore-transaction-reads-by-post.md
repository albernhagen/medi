---
title: Reads in a Firestore transaction use the POST forms, and a refused transaction waits before it is tried again
status: proposed
date: 2026-12-26
---

# ADR-0069: Reads in a Firestore transaction use the POST forms, and a refused transaction waits before it is tried again

## Context

ADR-0067 checks the 25-area limit in a Firestore transaction over REST. Its reads were GET requests with the transaction in the URL. The Firestore emulator never answers those: it can't read the `transaction` parameter (`Unmapped JavaType: BYTE_STRING`) and leaves the request open. So no area could be saved locally. Its three tries also followed each other at once, so creates that met once met again: of 12 at the same moment, 11 failed.

## Decision

This replaces two parts of ADR-0067's "The limit is checked twice". The rest of ADR-0067 stands.

- **Reads in a transaction are POST requests with the transaction in the JSON body:** `documents:batchGet` for the user's document and `:runQuery`, limited to the most areas allowed, to count the areas. Firestore documents both for the live service and the emulator answers both. A query answer with no entries, or with an error in one, is a failed read, never a count of zero.
- **A transaction refused for contention is tried at most 5 times in all.** Before each retry it waits a random time, at most 100 ms before the first and doubling after that, so the waits add up to at most 1.5 seconds. A cancelled request stops waiting. Then the API answers 503, as before.

## Consequences

- Saving an area works on the emulator, and the integration tests there cover it.
- The unit tests' fake Firestore refuses a read with the transaction in its URL, as a stand-in for the emulator's silence.
- A create that keeps colliding answers up to 1.5 seconds later than before.
