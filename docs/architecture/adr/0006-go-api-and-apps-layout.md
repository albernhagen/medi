---
title: Go API as a stack component, apps/ monorepo layout
status: accepted
date: 2026-12-08
---

# ADR-0006: Go API as a stack component, `apps/` monorepo layout

## Context

The brief names Next.js, a daily email job and Claude summaries, but not a Go service. The repo already holds a Go API (`backend/medi`) that aggregates weather (Open-Meteo, NWS), avalanche (avalanche.org) and location (USGS, OpenStreetMap) data into domain models. It also carried a committed build binary and IDE folders.

## Decision

- The Go API is a component of the stack. It owns provider clients and the aggregation of forecast data; the web portal and the email job consume it.
- Deployable applications live under `apps/`, one directory each. The Go API is `apps/api` (its own Go module); the web portal will be `apps/web`.
- Go build output (`bin/`, `apps/api/cmd/api/api`) and IDE folders (`.idea/`) are not committed and are covered by `.gitignore`.
- `apps/api/CLAUDE.md` defers to the root `AGENTS.md`.

## Consequences

- One layout for every app; CI and docs address `apps/<name>`.
- The API keeps its own tooling (gofmt, swag); `.prettierignore` skips `/apps/api`.
- `git mv` keeps file history.
