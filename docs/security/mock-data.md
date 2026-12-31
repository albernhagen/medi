# Security: made-up data

Covers the two test tools behind the made-up-data stack (MEDI-669, [ADR-0285](../architecture/adr/0285-mock-data-comes-from-a-proxy.md), [feature](../features/mock-data.md)): `mockproviders`, an HTTPS proxy that answers for the outside services, and `mockseed`, which adds test accounts and a [made-up season](../features/mock-season.md) of stored history, and made-up avalanche reports when asked, to the emulators. Both run on a developer's machine or in CI, never in production.

## Entry points

| Entry point                               | Who can reach it                                       | Authn/authz | Note                                                                                                        |
| ----------------------------------------- | ------------------------------------------------------ | ----------- | ----------------------------------------------------------------------------------------------------------- |
| `mockproviders`, port 8899                | Processes on the same machine, and the compose network | None        | Published on 127.0.0.1 only. It refuses an address that is not loopback unless compose passes `-in-compose` |
| `/_mock/log`, `/_mock/fail`, `/_mock/set` | The same                                               | None        | Change only which made-up answer comes back                                                                 |
| `mockseed` command                        | A developer, and compose at each start                 | None        | Writes to local emulators only                                                                              |

## Mitigations in place

- **Not in production:** the tools have their own image. The production Dockerfile copies named programs, and its `.dockerignore` leaves out both tools' source and the made-up season. A Go test fails if either changes.
- **No switch in the product:** the API, the web app and the jobs have no mock or test-user setting, and the checks that keep the emulators local are unchanged. Test accounts exist only in the Auth emulator. The made-up avalanche reports are in a package that only the two tools and the tests may use; `TestNoProductCommandHoldsTheSamples` checks every command.
- **No way out:** the proxy has no code that opens an outside connection. An unknown host, path or port answers 502. A test puts a real server behind such a request and checks that nothing reaches it.
- **Certificate authority:** made at each start and valid for 90 days. Its key stays in memory and is never written. The certificate goes to a volume that only this stack mounts. Medi's docs never tell anyone to add it to a system's or everyday browser's trusted list. The Chrome command for the map accepts any certificate, so it uses a throwaway profile.
- **Only made-up danger:** no recorded rating, warning or forecast text is served, so an old real one can't pass for a current one. The made-up texts say they are made up, and so do the zone names of the stored history.
- **The seed refuses** a project that doesn't start with `demo-`, and an emulator address that is not loopback or compose's `firebase-emulators`, before it calls anything.
- **No secrets:** the keys in `compose.mock.yaml` are the word `made-up`. Emails are `example.com` addresses. The log lists hosts and paths without the query, and a notification's path and size, never a header or a body.
- **Size limits:** a request body stops at 4 MB, and each list in the log at 1,000 entries.

## Open risks

| ID           | Risk                                                                                                                                       | Severity | Status   | Owner | Mitigation / next step                                                                                           |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------ | -------- | -------- | ----- | ---------------------------------------------------------------------------------------------------------------- |
| R-MEDI-669   | A page open in the developer's browser can send `POST /_mock/fail` or `/_mock/set` to port 8899 and change which made-up answer comes back | low      | accepted | Andy  | It reaches made-up data only, and can't read the answer                                                          |
| R-MEDI-669-2 | A screenshot of this stack could be taken for a real avalanche forecast                                                                    | low      | accepted | Andy  | The forecast texts say they are made up; the danger table and the numbers alone don't. Say so when you share one |
