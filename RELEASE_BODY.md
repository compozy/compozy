## 0.8.21 - 2026-12-29

### Bug Fixes

- Keep daemon logs current in the local observability stack (#2605)
- Stop child sessions with their parent and clear alerts from every surface (#2608)
- Enforce daily budgets for Global always-on instances (#2614)
- Require repository formatting in preflight (#2619)
- Bind stopped subagent settlement and audit cached web shards (#2624)
- Publish project hooks before approval returns (#2628)
- Send sign-in clicks to the prompt above a desktop page (#2629)
- Preserve the session runtime when its save fails (#2631)
- Keep the confirmed worktree binding after mobile recovery (#2633)
- Keep a running turn when Escape is pressed in the composer (#2641)
- Mark failed delegations as seen (#2635)
- Classify canceled credential requests and log store errors (#2646)
- Isolate CompozyOS daemon shutdown failures (#2649)
- Keep issued account grants polling during unrelated backoff (#2650)
- Recover session cleanup when the local store is slow (#2648)
- Preserve hosted tools during Codex proxy replacement (#2636)
- Release the database writer between case recovery rows (#2647)

### Features

- Restart a Swarm member with a fresh context (#2609)
- Deliver specs through Swarm and preserve stopped turn outcomes (#2623)
- Show agents on a map and let them work on any computer (#2637)
- Make the session message forwarding limit configurable (#2651)

### Performance Improvements

- Reduce session catalog, transcript and panel overhead (#2606)
- Bound concurrent agent starts and reduce ACP session overhead

### Refactoring

- Remove expired v0.8.21 compatibility shims

### Testing

- Measure the page area again in E2E-005 and cover 1 px picture bounds (#2626)
- Take the transcript position again before each diagram scroll in E2E (#2630)
- Measure agent input on a hidden page of the desktop app (#2627)
- Return an empty patch from the SDK describe hook fixture

### Release Notes

#### Breaking Changes

##### Update notification relays, window clients and extensions

- Use a notification relay that accepts `expires_at`. The daemon no longer retries a rejected notification without its deadline.
- Remove `deprecations` from parsers for window command previews and results. HTTP and UDS now omit this field.
- Register each SDK hook with `extension.Hook` in Go or `extension.hook` in TypeScript.
  The build rejects declarations without a handler.
- By default, `sessions/events` returns the latest 200 matching events.
  For the full history, start with `forward: true`, `limit: 200` and `offset: 0`.
  Use the last sequence on each page as the next `offset`.

#### Features

##### See your agents on a map and send work to another computer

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

##### Follow spec delivery in Swarm

The spec conductor now leads one Swarm for implementation and review. Enable Swarm before you start delivery.
Open **Swarm** in the conductor session to follow assignments, questions and results.

This replaces the experimental Spec Cycle panel and removes its attach and panel read tools.
Spec authoring and the approval page remain available without Swarm.

Back up the complete CompozyOS home before the upgrade. The first write upgrades each Swarm store to schema 26.
A schema 24 binary cannot open that store after migration 25 commits.
Use a schema 26 binary to recover the current store. An earlier backup lacks later worktree selections and pending stops.

##### Restart a Swarm member without losing its work

A Swarm member can now start again with a fresh context. It keeps its name, working copy, branch, commits
and uncommitted files. The lead writes a new brief, and `ext__swarm__restart` opens a new session for the member.

- The lead restarts a member for an unrelated task, or when the member repeats small variants without a result.
  Swarm never restarts a member without a call.
- The earlier session stays archived and readable. Open the member in the panel to see **Earlier sessions**.
- The token totals and the spend limit include all sessions of the member.
- If CompozyOS stops during a restart, Swarm completes or cancels it after the next start. The files stay.
- An extension can pass `worktree_id` to `sessions/children/create` to start a child on a checkout that it created.

The upgrade changes the Swarm database, and an older release cannot open it.
Make a [backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
See the [Swarm guide](https://compozy.com/docs/extensions/swarm/#restart-a-member).

#### Fixes

##### A new session accepts its first prompt after a crash

If CompozyOS ended without a clean stop, a session that had no prompt yet refused its first prompt with
`session_not_active`. The next prompt now starts it. An agent, an extension or an automation can also stop it.

##### The HTTP sign-in form of a desktop page accepts the first click

On **This computer**, a click on **Sign in** sometimes went to the page below the form. The form stayed open,
and the site got no credentials. While a page shows a sign-in form, a dialog or a file chooser, the page below
it now gets no input. The click goes to the form.

##### Identify the session that sends a prompt to another computer

With `--computer`, `compozy session prompt` now identifies the managed session that runs the command.
Previously, the receiver could see the operator as the sender.
The CLI rejects `--from-session none` and other session IDs in this case.
The native tool resolves attachment paths on the selected computer.
A person at a terminal still sends as the operator.

**Migration notes.** Without `--computer`, a managed session still sends as the operator by default.
The CLI prints a warning on standard error.
Use `--from-session auto` now to send as the current session.
In v0.8.22, the CLI removes the local operator default for managed sessions.
Use `--from-session none` to request local operator input explicitly.
