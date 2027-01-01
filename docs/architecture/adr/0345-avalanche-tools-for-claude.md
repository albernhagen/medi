---
title: Claude's avalanche tools use the site's account check and say when records are limited
status: proposed
date: 2027-01-01
---

# ADR-0345: Claude's avalanche tools use the site's account check and say when records are limited

Adds to [ADR-0327](0327-caic-avalanches-stored-for-its-readers.md) (avalanches reported to CAIC, the Colorado Avalanche Information Center, go only to its readers) and [ADR-0239](0239-the-owner-picks-caic-readers-on-the-admin-page.md) (at most 3 accounts read CAIC's Regional Discussion).

## Context

Claude can call Medi's tools for a signed-in person ([ADR-0333](0333-mcp-sign-in-for-claude.md)). MEDI-834 adds avalanche tools. Two kinds of data are limited to CAIC's readers: the Regional Discussion and the avalanches reported to CAIC. ADR-0327 and [ADR-0338](0338-avalanche-map-from-season-lists.md) say only `GET /avalanche/activity` and `GET /avalanche/map` may read the second kind, and that another account can't tell that Medi has any. The ticket asks the tool to say that some records are limited.

## Decision

- **One check.** `isCAICReader` decides for the signed-in account of a tool call, as for a route. It takes the request's context, so routes and tools call the same function. There is no list for Claude.
- **Three places may read CAIC's avalanches:** `GET /avalanche/activity`, `GET /avalanche/map` and the tool `list_nearby_avalanches`.
- **The tool says that records are limited, and never whether there are any.** The sentence depends on the place (in or near Colorado) and the account, not on what is stored. The routes still say nothing.
- **The Regional Discussion has one path.** The route and the tool call the same function, which checks the account before it asks CAIC anything.
- **The tools keep nothing.** They add no cache. CAIC's text stays in the service's own cache, which is only read after the account check.
- **Collecting doesn't change.** A tool call for a place near Colorado can start a collection of CAIC's avalanches, whoever asks, as a page's request does. ADR-0327 settled that collecting doesn't depend on who asks.

## Alternatives

- **No CAIC data for Claude at all:** simpler, but its readers would get less from Claude than from the site.
- **Say nothing about limited records:** Claude would tell a person that nothing slid near a Colorado pass when Medi only left the records out.
- **Say how many were left out:** tells another account what CAIC has.
- **Start no collection for an account that isn't a reader:** makes the collector depend on the readers, which ADR-0327 rules out.

## Consequences

- CAIC's text reaches Claude, an outside service, for its readers ([R-MEDI-834](../../security/risks/R-MEDI-834.md)).
- Any invited person who asks Claude about Colorado learns that Medi has CAIC's records for some accounts.
