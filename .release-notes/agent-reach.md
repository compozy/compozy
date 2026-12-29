---
title: See your agents on a map and send work to another computer
type: feature
---

**Full access now includes every project, profile and connected computer.**
An agent at this level can send messages, run commands and manage other always-on agents without asking you first.
Explicit folder limits, tool restrictions and device permissions still apply.

To require a question for each new destination, choose **Approve reads**, **Accept edits** or **Auto-review**.
**Allow for this session** covers that destination. A later action can still need approval.
**Deny all** keeps the agent in its starting project or User scope.
If you previously granted wider access, remove it too. That grant permits access even at **Deny all**.

Open **Sessions → Map** and choose **Offices**, **City** or **Islands**.
Follow a line to see who started a session or sent a recent message. Select a character to open its session.
Choose a head in the agent editor. For an always-on agent, you can also choose the body that the map shows.

**Migration notes.** [Make a backup](https://compozy.com/docs/operations/backup-and-restore/) before the upgrade.
Older versions cannot open the upgraded databases. Review your agents after the upgrade.
Update both computers for sender attribution. A new sender blocks writes to an older computer.
An older sender can still appear as the operator.
Use `compozy__session_link` and `compozy__session_unlink` only on the local computer.
