# Claude's log tool

Medi's owner can ask Claude what the production site or a job logged, and Claude reads the lines itself (MEDI-904, [ADR-0386](../architecture/adr/0386-claude-reads-production-logs.md)). The tool is `read_logs` on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. It only reads. Security: [claude-log-tools.md](../security/claude-log-tools.md).

One in, one out: it replaces the tickets that asked Andy to look for a line in the production log.

## Product

Only the owner can use it. It isn't in anyone else's list of tools, and a call from them gets the protocol's own "unknown tool" error.

| Input         | What it is                                                                                                                                                      |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `service`     | `medi-api`, `medi-web`, `medi-alerts`, `medi-benchmark`, `medi-digest`, `medi-forecast-check` or `medi-video-forecast`                                          |
| `start`       | The oldest time, with a time zone                                                                                                                               |
| `end`         | The newest time, at most 48 hours after `start`. Now when left out                                                                                              |
| `text`        | Optional. Only lines that hold this text, in any case. Plain text, at most 200 characters                                                                       |
| `minSeverity` | Optional. Only lines at least this severe: `debug`, `info`, `notice`, `warning`, `error`, `critical`, `alert` or `emergency`. Lines with no known severity stay |

The answer has `lines`, newest first, at most 200 and 60,000 characters in all. Each has its `time` (UTC), `severity` and `text`.

- **Severity** is Cloud Logging's. When that has none, it is the level written in the line, which is how the API and the jobs write it. Otherwise it is `unknown`.
- **A request** shows as its method, path, status and duration, such as `GET /forecast 200 35 ms`.
- **Private parts are replaced:** `[email]`, `[ip]`, and `[removed]` for URL queries, request headers, tokens, keys, codes, coordinates (`latitude=39.64`, `39.64,-105.87` or `3964_-10587`) and any run of 32 or more letters and digits. `text` is compared with the line as shown, so a replaced part can't be searched for.
- **A line** over 2,000 characters is cut and says so.
- **`cut`** is true when more lines matched, and **`incomplete`** when the search stopped before it reached `start`. `note` says which `end` to ask with next.

| Answer                       | When                                                                                    |
| ---------------------------- | --------------------------------------------------------------------------------------- |
| What is allowed              | The service isn't in the list, the times are over 48 hours apart, or `end` is too early |
| "no access yet"              | Google refused: the role in `infra/prod` isn't applied                                  |
| "can't be read right now"    | Cloud Logging failed, took too long or its limit of 60 requests a minute is reached     |
| No lines, for an old `start` | Google keeps the lines for 30 days                                                      |

To try it without production, use the [made-up-data stack](mock-data.md), which has a stand-in for Cloud Logging.

## Architecture

- `apps/api/cmd/api/mcptools_logs.go` has the tool, registered with `addOwnerMCPTools` ([ADR-0376](../architecture/adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md)): a second owner check, the times, the notes and the errors in plain words. `newMCPConnection` in `mcp.go` builds what it reads from.
- `internal/prodlogs` has the rules: the list of services, the limits, the filters, a line's severity and text, and `redact.go`. It owns the `Source` port, which has one method, to read a page.
- `internal/providers/cloudlogging` is the adapter. It makes one kind of request, `entries.list`, with the API's service account token from Cloud Run. It asks for Cloud Run's request, output and system logs, never the audit logs.
- The API reads pages of 1,000 entries, newest first, until it has 201 matches, reaches `start`, has read 10 pages or has paged for 20 seconds.
- With the Firestore emulator the API sends a made-up token, so a local stack never uses a real one. In the normal local stack Google refuses it, and the tool answers "no access yet".
- **To add a Cloud Run service or job,** add it to `services` in `internal/prodlogs/prodlogs.go`. A test fails when that list and `infra/prod` differ.
- Tests: `cmd/api/mcptools_logs_test.go` calls the tool through `/mcp`. `internal/prodlogs` has the rules and the private parts, `internal/providers/cloudlogging` the request and the failures, and `cmd/mockproviders/services_test.go` the real client against the stand-in.
