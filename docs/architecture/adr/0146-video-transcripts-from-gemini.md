---
title: Chris Tomer's video transcripts come from Gemini, found with the YouTube Data API
status: proposed
date: 2026-12-30
---

# ADR-0146: Chris Tomer's video transcripts come from Gemini, found with the YouTube Data API

## Context

MEDI-420 is the data half of showing Chris Tomer's forecast in Medi, from the "Mountain Weather Update" videos on the YouTube channel @TheChristomer. Medi needs the text of the newest one. Andy chose the Gemini route on 2026-12-29 after a test: Gemini 3.8 Flash turned a 27-minute video into a clean timed transcript. Numbers shown on screen are left out: two readings of the same map disagreed.

This adds two outside services, the YouTube Data API and the Gemini API, and two keys.

## Decision

- A new command, `apps/api/cmd/videoforecast`, runs the domain package `internal/videoforecast` over three ports: `Uploads` (adapter `internal/providers/youtube`), `Transcriber` (adapter `internal/providers/gemini`) and `Store` (adapter `internal/videoforecast/firestorevideos`).
- The video is found with the YouTube Data API only, with an API key (`MEDI_YOUTUBE_APIKEY`). Medi never fetches youtube.com. Gemini gets the video's public address and reads it itself.
- Gemini is called over REST (`generateContent`) with low media resolution and low thinking. The model is a setting, `MEDI_GEMINI_MODEL`, default `gemini-3.8-flash`.
- Transcripts are stored in Firestore as `videoTranscripts/{videoId}`. A run stops before Gemini when the newest video is stored.
- Gemini requests are capped at 3 a UTC day in all, counted in `geminiCalls/{YYYY-MM-DD}` in a transaction, as the Claude cap is (ADR-0079).
- Without `MEDI_GEMINI_APIKEY` the feature is off: the command logs that and exits 0.

## Options not taken

- Read captions or the page from youtube.com: against YouTube's terms, and the ticket rules it out.
- Use the service account's token for the YouTube Data API: Cloud Run's metadata token carries the `cloud-platform` scope, and the YouTube Data API wants a YouTube scope for OAuth calls. An API key is the documented way to read public data.
- `gemini-3.5-flash-lite`: faster and cheaper, but in a side-by-side test it skipped minutes of speech and misheard an amount. It stays one setting away.
- Search the channel with `search.list`: 100 quota units a call against 3 for the uploads playlist.

## Consequences

- The infra ticket adds two secrets, a Cloud Run job running `/app/videoforecast -project <id>` and a schedule. The image already holds the binary.
- Spend is bounded by 3 Gemini requests a day, each capped at 32,768 output tokens; a stored video costs nothing on later runs.
- Stored text is a third party's words and untrusted input to whatever summarizes it next (R-MEDI-420).
