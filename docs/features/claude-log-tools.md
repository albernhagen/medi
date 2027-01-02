# Claude reads the production logs

Claude, connected to Medi as the owner, can read the log lines of Medi's own services and jobs (MEDI-904). So Andy no longer has to look up a line by hand. The tool is on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. Security: [claude-log-tools.md](../security/claude-log-tools.md). Decision: [ADR-0943](../architecture/adr/0943-claude-reads-production-logs.md).

One in, one out: nothing goes in the product. It replaces looking up lines in Google's console by hand.

## Product

`read_logs` is for Medi's owner only. For anyone else it isn't in the list of tools, and a call gets the same answer as a tool that doesn't exist. It only reads.

It works in production once the API's account has the role Logs Viewer (`infra/prod/identities.tf`). Until then it says that Medi has no access yet.

| Input         | What it is                                                                                                                                                                                                                              |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `service`     | `medi-api`, `medi-web`, `medi-digest`, `medi-alerts`, `medi-video-forecast`, `medi-forecast-check` or `medi-benchmark`. Without `medi-` works too                                                                                       |
| `from`, `to`  | The time range, at most 48 hours, as times with their zone. `to` is now when left out. For exactly 48 hours give both                                                                                                                   |
| `text`        | Optional. Only lines with this text, in any case, up to 200 characters. It is plain text, never a query. It is looked for in the line as the tool shows it, so part of an earlier answer works. The name of a field alone finds nothing |
| `minSeverity` | Optional. Only lines at least this serious: `DEBUG`, `INFO`, `NOTICE`, `WARNING`, `ERROR`, `CRITICAL`, `ALERT` or `EMERGENCY`. Cloud Run marks a request answered with 4xx as `WARNING` and with 5xx as `ERROR`                         |

An input it can't use is refused with what is allowed, and nothing is asked of Google.

### The answer

`lines`, newest first, each with `time` (UTC), `severity` and `text`.

- **Severity** is Cloud Logging's. When that has none, it is the level written in the line, such as the `level` in the API's JSON. A line with neither is `UNKNOWN`, and stays in the answer whatever `minSeverity` is.
- **A request** is its method, path, status and duration, such as `GET /areas 200 0.120s`. Nothing else of it is returned.
- **A JSON line** is its message, then its other fields as `name=value`.
- **A long line** is cut at 2,000 characters and ends with `[line cut]`.
- **`cut`** is true when more lines matched than the answer holds: 200, or fewer when they are long, because an answer is at most 60,000 characters of JSON. `note` says how to ask for the older ones.
- **`incomplete`** is true when Cloud Logging stopped before the start of the time range, so older lines may be missing. Ask for a shorter range.

### What is hidden

| In the line                                                                 | In the answer      |
| --------------------------------------------------------------------------- | ------------------ |
| An email address                                                            | `[email]`          |
| An IP address                                                               | `[ip]`             |
| A request header, to the end of its line                                    | `[request header]` |
| What follows the `?` of a web address, tokens, sign-in codes, named secrets | `[hidden]`         |

Long random words, such as a Firebase user ID, are hidden as tokens too. Hidden values can't be searched for.

### When it can't read

The tool says that the logs can't be read right now, or that Medi has no access yet. Google's own words stay out of the answer, and only the status goes to Medi's log. A search that fails halfway gives the error, never half an answer.

## Architecture

- `apps/api/internal/prodlogs` has the rules: the list of services, what may be asked, the level of a line, the caps, and in `redact.go` what may be shown. Its port, `Source`, returns one page of entries and can do nothing else.
- `apps/api/internal/providers/cloudlogging` implements it with Cloud Logging's `entries.list`. It asks for the output, requests and container messages of the named service, and not for audit logs. The words of the owner's text go in the query as quoted strings, and `prodlogs` then looks for the whole text in the line.
- `apps/api/cmd/api/mcptools_logs.go` has the tool, registered with `addOwnerMCPTools`.
- In production the token is the service account's, from Cloud Run. With the Firestore emulator it is the word `made-up`. In the [made-up-data stack](mock-data.md) a stand-in answers (`cmd/mockproviders/logs.go`). In the normal local stack Google refuses the made-up token, and the tool says that Medi has no access yet.
- One call makes at most five requests and takes at most 45 seconds. Google allows a project 60 requests a minute.
- **A new Cloud Run service or job** goes in `prodlogs.Services` and in the description of `service` in `mcptools_logs.go`. Tests fail until both have it.
- Tests: `internal/prodlogs` has the rules, `internal/providers/cloudlogging/client_test.go` the query and failures, `cmd/api/mcptools_logs_test.go` the tool through `/mcp`, and `cmd/mockproviders/services_test.go` the stand-in.
