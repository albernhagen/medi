---
title: CAIC's field reports are collected with its avalanches, under the same lease and stop, and hold them when served
status: proposed; amended by ADR-0939: a job collects once a day, and a failure of either feed is tried again that day
date: 2027-01-01
---

# ADR-0357: CAIC's field reports are collected with its avalanches, under the same lease and stop, and hold them when served

Extends [ADR-0327](0327-caic-avalanches-stored-for-its-readers.md) (the avalanches reported to CAIC, the Colorado Avalanche Information Center, are collected for everyone's reads and served only to CAIC's readers).

## Context

People also report what they saw to CAIC when nothing slid: cracks, a collapsing snowpack ("whumpfing"), weak layers. On 2026-12-31 Andy asked for these US reports, starting with Colorado, under ADR-0327's rules. CAIC has them in a second unpublished feed on the same host, `observation_reports`. One report there can have several avalanches in the first feed, and each avalanche names its report.

Medi's record already allows a report without an avalanche ([ADR-0287](0287-stored-avalanche-reports.md)). It had no place for weak layers, for how strong a sign was, or for the link between the two feeds.

## Decision

- **One collection reads both feeds.** It reads the avalanches' newest pages, then the field reports' newest pages, then older pages of each. One lease, one half hour between collections, one robots.txt check for both paths and one `blockedAt` cover both. So a refusal of either stops both, and no two requests are less than 2 seconds apart.
- **Each feed keeps its own place.** The pages read so far are in `avalancheSources/caic` for the avalanches and `avalancheSources/caic_reports` for the field reports. A failure of one feed leaves the other.
- **Field reports: pages of 50, at most 3 new and 3 older a collection, this season only.** A season starts on 1 October. Older reports are left alone: not stored, and not hidden when Medi has them from the season before.
- **Same source, same filter.** They are stored as `caic` with the ID `report-{CAIC's ID}`. So every rule that keeps `caic` from other accounts covers them with no change.
- **Linked when served.** An avalanche's record has the ID of its field report in `reportId`. The search near a point puts the avalanches into their report and lists them once. The records stay apart, so the map and its season lists don't change. Avalanches stored before this have no `reportId` and are matched by the address of the original report, which both feeds give.
- **Signs of instability in Medi's codes:** `cracking`, `collapsing` and `none`, with CAIC's own word for the strength. `none` needs both to have been looked for. CAIC's are mapped when collected. Avalanche Canada's are mapped when read, by its adapter, because its reports are already stored with its own codes.
- **The private fields have no place in the Go types:** names, organization, route, CAIC's staff comments and photos.
- **When more than 200 reports are found,** the oldest ones without an avalanche are left out of the answer first. Otherwise a busy month of field reports would push avalanches out of the site's list.
- **HTML to text moves to its own package,** `internal/htmltext`. The function was in the AI summary's package, which depends on Medi's settings, and the collector may not.

## Consequences

- A collection can take 16 requests and robots.txt, up from 10. A reader still waits at most 10 seconds.
- CAIC's credit is `stale` until both feeds are read for the days asked for. Just after the release that is a few collections.
- When Avalanche Canada adds a code for a sign, adding it to the adapter's table covers stored reports too.
- One avalanche in two reports isn't noticed, for either source.
- A busy answer for CAIC's readers is longer: up to 200 reports with their words.

## Options not taken

- **A second source with its own lease and stop:** two collections could ask CAIC at the same moment, and a refusal of one would have to reach the other while it runs.
- **Store the report and its avalanches as one record:** the two feeds arrive at different times, and the map would need its lists made again.
- **Read Avalanche Canada's whole history again to store the new signs:** about 130 requests to it, for a table that can be applied when reading.
