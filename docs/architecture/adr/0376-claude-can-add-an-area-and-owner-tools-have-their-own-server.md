---
title: Claude can add a saved area, and the owner's tools are on a server of their own
status: proposed
date: 2027-01-01
---

# ADR-0376: Claude can add a saved area, and the owner's tools are on a server of their own

Adds to [ADR-0333](0333-mcp-sign-in-for-claude.md) (Claude's sign-in) and [ADR-0365](0365-claude-has-one-share-of-the-open-meteo-cap.md) (Claude's share of the Open-Meteo cap).

## Context

Until now every tool Claude can call only read, and everyone got the same tools. MEDI-835 adds tools for a person's own saved areas, one that saves an area, and one only Medi's owner may see. The risk file for Claude's sign-in asked for a Disconnect button before a tool could change anything. AI summaries have a small monthly budget that a chat must not spend.

## Decision

- **One tool may write, and it can only add.** `save_area` calls the same service as `POST /areas`, under the token's user ID. Renaming, deleting and alert choices stay on the site.
- **It ships before the Disconnect button** (MEDI-869). Andy asked for adding areas through Claude on 2026-12-31. It can only add, and [a runbook](../../runbooks/end-claude-connection.md) ends a connection by hand.
- **No guessing.** A name saves only when one place has exactly that name. Any other result is an error that lists the places, because Claude can't undo a save.
- **One area per point for Claude.** The site lets a person save their own place twice at one point, and they see it happen. A tool call can be sent twice without anyone seeing, so the domain has a rule the tool turns on (`areas.NewArea.OnePerPoint`). The `Store` port's `Create` checks it in the transaction that writes the area, so two calls at once can't both save.
- **Two MCP servers in one process.** One has everyone's tools. The other has the owner's too. The account picks the server on each call, so for anyone else an owner tool is neither listed nor callable. The tool checks the account again.
- **No people in the owner's tool.** It returns jobs and caps, and never the invite list, an email or a last-used day (Andy's answer on MEDI-837, 2026-12-31).
- **The tools hold stores, not services that write.** `App.claudeAreas` has the summary and transcript stores and nothing that can ask Claude or Gemini.
- **The site's answers, Claude's budget.** The comparison and the scores reuse what the site fetched and spend new Open-Meteo calls from Claude's share.

## Alternatives

- **Wait for the Disconnect button:** safer against a stolen token, which could add up to 25 areas. Andy chose not to wait.
- **Filter the tool list in one server:** one server less, but the list and the call would each need their own check, and a later owner tool could miss one.
- **Save the best match for a name:** fewer questions, and now and then the wrong pass on someone's page.
- **Make a summary when none is stored:** more helpful, but a few chats could use up the month's budget.

## Consequences

- A person's area names, points and alert choices reach Anthropic when they use these tools.
- A stolen token can add areas until it is ended ([R-MEDI-835](../../security/risks/R-MEDI-835.md)).
- A new owner tool is registered with `addOwnerMCPTools`. A test fails for any new tool that isn't marked as only reading.
- The Areas table's rounding now exists in the web and in Go.
