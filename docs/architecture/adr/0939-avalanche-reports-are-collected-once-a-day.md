---
title: Reported avalanches are collected once a day by the alerts job, on a schedule set for each source, and a read never collects
status: proposed
date: 2027-01-01
---

# ADR-0939: Reported avalanches are collected once a day by the alerts job, on a schedule set for each source, and a read never collects

Amends [ADR-0287](0287-stored-avalanche-reports.md) (reports are stored in one form, and a read that finds them old collects them), [ADR-0327](0327-caic-avalanches-stored-for-its-readers.md) (the same for the avalanches reported to CAIC, the Colorado Avalanche Information Center) and [ADR-0357](0357-caic-field-reports-beside-its-avalanches.md) (CAIC's field reports). What they say about the record, the pages, gaps, refusals and who may see CAIC's reports still holds.

## Context

A page view started a collection whenever the last one was more than 30 minutes old. One CAIC collection can make 16 requests and read robots.txt, so up to 48 collections a day were possible. CAIC's terms prohibit automated reading, so fewer requests are less risk.

On 2026-12-31 Andy decided: "Also for avalanche accidents and observations that can be daily. Let's be more efficient and minimize risk." Told that a new report can then take a day to show: "That's fine. And we can tune rules for other avalanche sources across other areas".

The alerts job already runs at 10 and 40 minutes past every hour, with access to Firestore.

## Decision

- **One table of schedules in the code,** `internal/readschedule`. An entry has a name, a time zone, one or more windows (first and last try), what counts as found in each window (one read, or an issue newer than a time of day) and the most tries a day. It has pure functions only: given the clock and what is remembered, is a read due? There is no settings page and no environment variable.
- **Two entries now,** CAIC's reports and Avalanche Canada's: from 5:10 AM America/Denver until the end of the day, once, at most 3 tries. 5:10 AM is before the 6 AM email. The long window lets a later run make up for one that never started.
- **The alerts job collects, after its alerts are sent.** It gives the collections 2 minutes inside its own 4. Nothing they do changes its exit code.
- **What was read is kept in the source's state document,** `avalancheSources/{source}`. It gains `triedAt` and `tries`. A try is counted in the same transaction that takes the lease, before the first request, so a process that dies has used one.
- **A collection in which either of CAIC's feeds fails is a failed one,** and so is one that is killed before both are in. The next run reads both again. Before, the other feed's success was enough, because the next collection was 30 minutes away.
- **A refusal is as before:** nothing more is asked until a person clears `blockedAt`.
- **Reads can't collect.** `avalanchelog` is split: `Service` reads the store and gets no client, and `Collector` has the clients. Only `cmd/alerts` may build a `Collector`; a test checks it.
- **`ok` means read in the last 26 hours:** a day, and 2 hours for the next day's tries. Every place that shows the reports says when they were read.
- **An empty page ends CAIC's history or a gap when it is still empty 20 hours later,** not 24. Two daily collections can be a few seconds less than 24 hours apart.
- **`MEDI_CAIC_COLLECT` is read by the alerts job.** It is on for a real project unless it says no, because the job's settings in `infra/` don't have it. A value that can't be read turns it off.

## How to tune a source

Change its line in `table` in `apps/api/internal/readschedule/readschedule.go`. No other source's reads change. Add a source with a new line and its name in the job's `Schedule` (`cmd/alerts/main.go`). Give a window's last try a few minutes more than the run it should allow: the step starts after the alerts. Two things don't follow by themselves: `FreshFor` in `avalanchelog/service.go` and `reports` in `apps/web/app/forecast/freshness.ts`, which say how old a daily read may be.

## Consequences

- At most 17 requests to CAIC on a normal day and 51 when every try fails, instead of up to 816.
- A new report takes up to a day to show. An answer is never held up by a source.
- CAIC's older seasons fill in at 4 new pages a day, so over weeks or months.
- When all 3 tries fail, the reports are marked `stale` until the next day, and `GET /avalanche/reports` and the AI summary's public reports, which can't say that they are old, go missing 26 hours after the last read.
- The map's season lists are made by the job's other runs, up to 48 a day, from Firestore alone.
- The `summarize` command has no Firestore, so its summaries have no public reports.

## Options not taken

- **A job and schedule of its own:** more to pay for and to keep, for a minute of work a day.
- **A longer time between collections started by reads:** a visitor would still wait, and requests would still follow the traffic.
- **The schedule in environment variables:** a change would need an infrastructure change, and a wrong value would show only in prod.
- **Skip the feed that worked when a try is repeated:** it saves a few requests on a bad day, for a second set of rules about what was read.
