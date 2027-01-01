---
id: R-MEDI-980
severity: low
status: accepted
owner: Andy
---

**Risk:** Claude's answer must follow a JSON schema, so a quotation mark that Claude forgets to escape now ends the field there, and the rest of the line is lost. The lost part could hold a doubt or a condition. Before, the whole answer was unreadable and nothing showed.

**Mitigation / next step:** The prompt asks Claude to escape quotation marks and its two examples show it. Every check of the field still runs, so no amount or quote he didn't say can show. "How sure he is" is a line of its own, and the video is linked beside the text. If shortened lines are seen, ask for his words in single quotation marks.

Part of [what Chris Tomer says](../tomer-video-summary.md).
