---
id: RT-computer-distribution
area: RT
title: Add a project and delegate work to a linked computer
persona: Ada
journey: J-operate-remote-computers
expected: The target registers one checkout and keeps its preference. One remote child returns commits and files without changes to the source checkout.
entry_points: compozy computer add-project; POST /api/computers/{id}/projects; compozy computer placement; compozy__subagent_delegate; compozy__subagent_status; compozy session subagents return
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-operator
---

1. Link A to B with the same account. Grant A `sessions:operate`, `settings:write` and `files:write` on B.
2. Set B to Normal. Give B access to the origin of a project that only A has. Enable load balancing on A.
3. On A, run `compozy computer add-project B --workspace example -o json`. Use a clone that takes over 30 seconds.
4. During the clone, send `POST /api/computers/{id}/projects` with the local `workspace_id`. Repeat through UDS after a lost response.
5. Expect one new checkout, one registration and the same path on each retry. Confirm that Auto lists B as a candidate.
6. Repeat with B on Manual only and a missing provider login. Check the provider name and unchanged preference in both languages.
7. Use a fresh project for each clone check. Remove each required permission separately. Confirm that each request identifies the missing permission and exits with code 1.
8. Restore all permissions. Try a project without an origin. Expect `project_no_origin`. Refuse Git access on B. Expect a Git message without credentials.
9. Restore Git access on B. Interrupt registration and restart B. Retry on A. Verify one registered checkout and no staging folder.
10. Use an older B with session move support and no `project-add/1`. Expect HTTP 200 and null values for `created` and `missing`.

11. Use two current daemons. Sign in to the provider on B. Allow the parent to reach B.
    Keep B on the computer list of A. Leave A off the computer list of B.
    On A, make an unpushed commit with ignore rules for the input and report. Make three uncommitted changes. Record HEAD, index and files.
12. Delegate from A by B's name with `isolation: "worktree"`, an ignored input in `files` and a report in `return_files`.
13. Confirm the starting commit on B, the three-file hint on A and the provider account. Repeat with B's ID.
14. Require a missing MCP server. Expect `computer_not_ready` and no row. Repeat with a setup command below Full access.
    For a separate run, remove a required MCP server on B after admission and before the final worktree check.
    Compare the HTTP response, `compozy__subagent_status` and `compozy session subagents show <subagent-id> --json`.
    Expect `computer.failure.code = mcp_server_unavailable` and the server name in `computer.failure.name`.
    Expect one English sentence in `error` with both names and no private path. Restore the server on B.
15. Restore the required tools and remove the setup command. Drop the start response. Expect `computer.start = unknown`. Restart A and B in sequence. Confirm one child and one first prompt.
16. Request approval and clarification on B. Check `computer.waiting_for` on A. Refuse an unauthorized answer. Answer from the authorized parent.
17. Disconnect B and cancel from A. Expect a pending stop until reconnection. Repeat between start and child creation.
18. On another run, commit a change on B, edit the ignored input and write a report. Leave one file uncommitted.
19. Disconnect after the result facts arrive. Expect a running row with pending code. Reconnect and interrupt one file export on B.
20. Confirm one result, the private ref and a failed file return with a deadline. Compare A's HEAD, index and files.
21. Change the report on B. Retry with `compozy session subagents return <session-id> <subagent-id>`. Expect pending files, then the original report.
22. Confirm the same ref and no second wake. Start a queued round with `prior_subagent_id`. Delete the prior and verify the starting commit.
23. Allow each parent to reach the other computer. Grant each source device `sessions:operate` and `files:write` on its destination.
    Set both hard limits to one. Delegate in both directions with `mode: "wait"`. End both parent turns after the calls return.
24. Confirm both children run and each parent wakes once. In a separate synchronous run, read the final result and expect no wake.
25. Delete a parent and restart the source. Confirm that its private refs and returned folders have gone.

26. Repeat step 12 with a new parent on A. Open that parent in the Web UI before B confirms the start. Expect B's name before the state in the card, the roster and the session list.
27. Before confirmation, check that the card cannot open a transcript. After confirmation, open the transcript from B.
28. Repeat steps 16 and 17. Expect "Needs you", then "Offline · last contact", then "Stopping when B is back". Answer with the keyboard only.
29. Repeat steps 18–20. Open the detail before the retry. Check Computer, Account, Placed, the merge result, the ref and the skipped files. Select Try again and expect a pending part.
30. Delegate on A with `computer: "local"`, `isolation: "worktree"` and `return_files`. Write the requested report. Expect a Files group and no Computer row.
31. Group the session list by None. In Together, expect the remote subagent one time, below its parent. In Separate, expect "Subagent of {title} on {computer}" under B.
32. Open the fleet map. Expect the remote subagent below its parent and one time in the counts. Repeat steps 26 to 31 in Portuguese, in light and dark.

33. Restore the hard limits. With load balancing on, turn off subagent distribution on A. Then turn off load balancing. Expect no distribution switch and `distribution.enabled = false` in `compozy__subagent_capabilities`.
34. Enable load balancing. Mark B as Normal. With only load balancing on, request one worktree with `computer: "auto"`.
35. Enable **Use other computers for subagents**. Confirm the next capabilities response lists B and its free slots without a restart. Reload Settings and confirm the switch stays on.
36. Set both limits to three on A and two on B. Keep the parent active on A. Use equal preferences.
37. Delegate six worktrees without `computer`. Hold each child in its first turn. Compare the result, row and status.
38. Expect two on A with `local_available`, two on B with `local_full` and two queued on A with `all_full`.
39. Cancel both queued requests. Free one slot on each computer. Submit two worktrees simultaneously. Expect one per computer. Replay each key and confirm unchanged counts.
40. Free one slot on B. Repeat step 12 without a computer name while A is full. Edit the input after submission. Expect the original bytes on B.
41. Commit one change on B and write the report. Confirm one returned commit, report and result. Verify that the checkout on A did not change.
42. Free local slots. Request shared work without `computer`. Then request a worktree with `computer: "local"`. Expect both on A. Check the reasons `shared_checkout` and `named`.
43. Omit `computer` for a worktree. Repeat with a check-in, a folder limit, an extra folder and a remote parent. Expect no remote probe.
44. Repeat during a merge or rebase, without origin, with Git LFS changes and with a changed submodule. Expect local work. For a missing origin and a local path as origin, check `local_checkout_state` and cause `no_origin`.
45. Below Full access, deny access to B. Then grant access but configure a setup command on B. Expect no prompt or remote start.
46. Restore access and remove the setup command. Fill A and free a slot on B. Disconnect B during transfer. Confirm a single queued row, unchanged inputs and cancellation on B after reconnection.
47. Disable distribution during a remote run. The run continues. A new worktree stays here without placement. Disable load balancing and repeat. Explicit `computer: "auto"` now returns `no_eligible_computer`.
