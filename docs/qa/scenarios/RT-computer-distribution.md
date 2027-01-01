---
id: RT-computer-distribution
area: RT
title: Add a project to a linked computer
persona: Ada
journey: J-operate-remote-computers
expected: Concurrent requests register one checkout on the destination and preserve its preference.
entry_points: compozy computer add-project; POST /api/computers/{id}/projects; compozy computer placement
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
2. Set B to Normal. Give B access to the origin of a project that only A has.
3. On A, run `compozy computer add-project B --workspace example -o json`. Use a clone that takes over 30 seconds.
4. During the clone, send `POST /api/computers/{id}/projects` with the local `workspace_id`. Repeat through UDS after a lost response.
5. Expect one new checkout, one registration and the same path on each retry. Confirm that Auto lists B as a candidate.
6. Repeat with B on Manual only and a missing provider login. Check the provider name and unchanged preference in both languages.
7. Remove each required permission separately. Confirm that each request identifies the missing permission and exits with code 1.
8. Try a project without an origin. Expect `project_no_origin`. Refuse Git access on B. Expect a Git message without credentials.
9. Interrupt registration and restart B. Retry on A. Verify one registered checkout and no staging folder.
10. Use an older B without `project-add/1`. Expect HTTP 200 and null values for `created` and `missing`.
