---
id: R-MEDI-904
severity: low
status: open
owner: Andy
---

**Risk:** Private parts of a log line are found by pattern. Something no pattern knows, such as a person's or a place's name, or coordinates in an unusual form, can leave Medi for Anthropic and stay in the owner's chat. Someone who steals the owner's Claude token can read the same lines. A bug in the API could reach every log of the project, because Google's role covers the whole project.

**Mitigation / next step:** Only the owner's account can use the tool, and it shows only Cloud Run's logs, without callers' addresses or browsers. Medi's own code keeps emails and tokens out of its logs, so for those the patterns are a second guard. It does log the coordinates of a lookup that failed, so for those they are the only one. If a private value shows up, add its pattern to `internal/prodlogs/redact.go` and stop logging it. To end a stolen connection: [runbook](../../runbooks/end-claude-connection.md).

Part of [Claude's log tool](../claude-log-tools.md).
