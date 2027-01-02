---
title: Run sessions and subagents on your linked computers
type: feature
---

You can now add a project to a linked computer, send work there and review the returned commits and files without changing your checkout.

- **Add project.** In **New session** or the computer details, select **Add project**. You can also run
  `compozy computer add-project <computer> --workspace <project>` on any plan.
  The destination clones from `origin` with its own Git access. You see which agent, provider or model it still needs.
- **Automatic limit.** **Settings → Computers** shows how many agents each computer runs. Set its limit or leave it empty for the calculated value.
  New linked computers start at **Manual only**. Existing preferences stay the same.
- **Auto.** At equal preference, new sessions use this computer while it has room. Auto can also create a worktree.
  Preview the reason in **New session** or with `compozy computer placement --workspace <project>`.
  Session details keep the original reason, including when work must wait.
  After a lost response, retry the same creation request with the same key within ten minutes. Keep both daemons running.
- **Subagents.** Select a computer by name or let CompozyOS choose one for a subagent with its own worktree.
  Shared work stays on the parent's computer. The subagent row shows the computer and its connection state.
  A remote subagent uses the provider account on that computer. Computers with the same account share its quota.
- **Files and commits.** Send listed files that Git ignores and request reports from a local or remote worktree.
  Review remote commits through a private Git ref. If a transfer fails, use **Try again** before the date in the subagent details.
- **Agent messages.** Agents can use Auto to create sessions. With `notify_on_complete`, each open remote question or approval request
  wakes the sender once. The final reply still arrives.

**Enable load balancing** and **Use other computers for subagents** both start off. Turn on the first switch for Auto.
Turn on both to distribute worktree subagents when the agent omits the computer. Turning off load balancing preserves the second setting.

**Compatibility**

- Auto skips computers without `placement/1`. Remote subagents also require `delegation/1`.
  A computer with the older clone operation but without `project-add/1` can still add a project.
  It cannot report whether it created the clone or what is missing. Update it before a retry to avoid a second clone after an interruption.
- The name `auto` is reserved. Until v0.10.0, an existing computer named `auto` still takes precedence in CLI session creation and agent selections.
  Use its ID in scripts. From v0.10.0, `auto` requests automatic selection in those calls.

**Before a downgrade**

Version 0.8.23 rejects either new key in `config.toml`, even with the default value.
Settings saves the subagent switch on the controller and each automatic limit on the computer it applies to.
On each computer you plan to downgrade, record the values you need. Use the current CLI to remove each saved key.

```bash
compozy config unset computers.automatic_limit --scope user
compozy config unset computers.distribute_subagents --scope user
```

Both settings have user scope only. If you manually added either key to a workspace or profile file, remove it there with an editor.

See [Automatic placement](https://compozy.com/docs/computers/controller#place-new-sessions-automatically) and
[Remote subagents](https://compozy.com/docs/sessions/subagents#run-a-subagent-on-another-computer).
