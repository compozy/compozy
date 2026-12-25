---
id: ET-extension-reload-isolation
area: ET
title: Change one extension while the others keep working
persona: Bruno
journey: J-extension-kit-lifecycle
expected: Install, update, enable, disable and removal of one extension stop and start only the processes of that extension. The other extensions keep their process ids and finish their calls. A client that disconnects during the change does not leave the extension stopped.
entry_points: compozy extension install|update|enable|disable|remove|status; PUT /api/extensions/{name}/enablement over HTTP and UDS; compozy__extensions_enable|disable; Web /marketplace/extensions
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-ext-kit-enable; ET-extension-profile-enablement; LP-live-run-survives-extension-disable
---

### Other extensions keep their process

Install two extensions that have a process, A and B. Record `pid` and `last_started_at` of both with
`compozy extension status <name> -o json`. Start a long tool call in B. Disable A, enable A, and update
A to another version. After each step the `pid` and `last_started_at` of B are the same, and the call
in B returns its result. Do the same with B in a second profile and as a development link in a
workspace.

### Calls of the changed extension

Start a tool call in A that needs two seconds and disable A during the call. The call returns its
result before the process stops. Start a call that needs one minute and disable A again. After about
five seconds the call ends with an error that says that the process stopped. No call reports an empty
success.

### Client that disconnects

Use an extension whose start needs about ten seconds. Send the enable request over HTTP and close the
connection after two seconds. The extension must be active after the start time, and its tools, hooks
and skills must be in the catalogs. Repeat with an extension whose start fails after ten seconds: the
previous state must come back completely.

### Process that does not stop

Use an extension that ignores the shutdown request and the first signal. Disable it. No second process
of the same extension may start while the old process is alive, and the status shows the reason.
