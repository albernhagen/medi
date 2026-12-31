---
title: National Weather Service warnings share the Canadian alert type, on their own route
status: proposed
date: 2026-12-31
---

# ADR-0226: National Weather Service warnings share the Canadian alert type, on their own route

## Context

Medi reads Environment Canada's alerts for Canadian points (ADR-0053) and had nothing for US ones. The National Weather Service (NWS) publishes active alerts per point at `api.weather.gov/alerts/active`, free and with no key. The daily email needs them now, and a later notification needs to tell an updated warning from a new one.

## Decision

- **One alert type.** `weather.WeatherAlert` gains an id, the ids it replaces, severity, start, issuer, link and an avalanche mark. Both sources fill it, and both routes return it.
- **A US route beside the Canadian one.** `GET /weather/alerts` answers for US points only and 404 `not_covered` elsewhere. `GET /weather/town-forecast` keeps the Canadian alerts, which share its cache and its credit line.
- **In the US, offline.** A point is in the US when its time zone is one used only there. Elsewhere NWS is never asked, so an empty answer always means "no warnings".
- **Warnings and watches only.** Canadian advisories and statements stay; US ones are left out.
- **The event's end decides**, not the message's expiry, which often comes hours earlier.
- **An avalanche warning shows once.** The summary builder leaves out NWS's when the avalanche forecast has a notice of the same kind, and keeps it otherwise.
- **A failure is an error**, also for an answer in an unexpected shape.

## Consequences

- A US area's summary bundle now has alerts, so its hash changes when a warning does. The bundle's shape is the same, so its version is too.
- When NWS fails, every US area in the email gets a block that says the warnings could not be read, as Canadian areas do when Environment Canada fails.
- A few warnings whose names end in neither word, such as "Civil Emergency Message", are not shown.

## Alternatives considered

- **One route for both countries.** It would need Environment Canada's credit and licence in some answers only, and would repeat what the town forecast route returns.
- **Ask NWS whether it covers the point.** One more call per point, and it can fail on its own.
- **Fetch every US alert and match areas in Medi.** Several MB per call, and NWS already matches the point.
