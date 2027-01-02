---
id: R-MEDI-904
severity: low
status: open
owner: Andy
---

**Risk:** The owner's Claude reads production log lines, and they reach Anthropic and the chat. Medi hides emails, addresses, headers, URL queries, tokens and codes by their form, so a value in a form the rules don't know could show. Coordinates and place names in a line are not hidden. Someone with a stolen token of the owner's could read the same lines. The API's account can read every log of the project but the Data Access audit logs, so a flaw in the API could reach the admin audit logs too, with the emails and addresses of whoever changed the project.

**Mitigation / next step:** The tool is the owner's alone, reads only and covers only Medi's own services. Medi's code is written not to log private values in the first place. If one shows up, fix the line that logs it and add its form to `apps/api/internal/prodlogs/redact.go`. To stop a stolen token, follow [End someone's Claude connection](../../runbooks/end-claude-connection.md). To narrow the account, replace the role with a log view of Cloud Run's logs.

Part of [Claude reads the production logs](../claude-log-tools.md).
