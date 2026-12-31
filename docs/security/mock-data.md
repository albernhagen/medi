# Security: made-up data for local tests

Covers `apps/api/cmd/mockproviders`, `apps/api/cmd/mockseed` and `compose.mock.yaml` ([feature](../features/mock-data.md), [ADR-0259](../architecture/adr/0259-made-up-data-through-a-proxy.md)). They are test tools on a developer's machine. None is deployed.

## Entry points

| Entry point                           | Who can reach it         | Authn/authz                                                   | Note                                                                                           |
| ------------------------------------- | ------------------------ | ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| Proxy, `CONNECT` and plain http, 8090 | Processes on the machine | None; published on 127.0.0.1                                  | Answers from code; a host or path it doesn't know gets 502. It never connects out              |
| `GET /_mock/log`                      | Processes on the machine | None                                                          | Hosts, paths and counts. No request body, key or query, and no push text                       |
| `POST /_mock/fail`, `POST /_mock/set` | Processes on the machine | None; refused with an `Origin` header, so not from a web page | Changes made-up answers only                                                                   |
| `mockseed -project <id>`              | Whoever runs it          | Refuses a project that is not `demo-` or an address not local | Checked before the first call. It writes with the emulators' own admin token, valid only there |

## Mitigations in place

- **Nothing to switch on in production.** The API, the web app and the jobs have no mock, bypass or test-user setting. A test fails if any product Go file names either tool. The test accounts exist only in the Auth emulator, and the guards that refuse an emulator outside a local `demo-` project are unchanged ([sign-in.md](sign-in.md)).
- **Not in the production image.** The tools have their own Dockerfile. A test fails if `apps/api/Dockerfile` names one of them, or builds or copies anything not listed by name.
- **The certificate authority is short-lived and narrow.** It is made at each start. Its key stays in memory and is never written or logged. Its certificate can vouch only for the hosts with a stand-in, and lasts a year at most. Only the containers of `compose.mock.yaml` are told to trust it. Never add it to a system or browser trust store.
- **Local only.** The proxy refuses to listen on an address other machines can reach unless it gets `-any-address`, which only its container uses. Compose publishes the port on 127.0.0.1.
- **No secrets.** Every key in `compose.mock.yaml` is the word `mock`. The people are `@example.com` addresses. The video transcript is written for the tests and says so.
- The containers run as a non-root user with a read-only file system, no Linux capabilities and `no-new-privileges`.

## Open risks

| ID           | Risk                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                                                                                                |
| ------------ | ------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-669   | Someone who can set `HTTPS_PROXY` and `SSL_CERT_FILE` on the production service could feed it made-up answers | low      | open   | Andy  | True of any Go program, with or without this tool. Changing those settings needs deploy rights ([prod-infra.md](prod-infra.md)); Terraform and the deploy set neither |
| R-MEDI-669-2 | A stand-in can drift from the real service, so a page passes here and fails live                              | low      | open   | Andy  | The stand-ins answer the real clients in tests; the integration tests that call the live services stay the check on the real format                                   |
