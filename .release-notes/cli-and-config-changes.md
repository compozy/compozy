---
title: Check your scripts for these CLI and config changes
type: improvement
---

- An unknown subcommand or an extra argument now fails with exit code `2`. Before, the command printed the help and ended with `0`.
- A request without an answer in time ends with exit code `69`. With `-o json`, errors are JSON objects.
- `compozy session prompt` prints the answer of the agent in human output.
- `compozy config`, `compozy doctor` and other repair commands work when the configuration is broken or the daemon is stopped.
- `compozy daemon stop` also stops the user service, so the daemon does not come back before the next login or the next `compozy daemon start`.
- `limits.max_concurrent_agents` now applies. Earlier releases showed `20` and did not apply it. CompozyOS changes a stored `20` into a comment at the first load, so your agents have no limit until you set one.
- `daemon.reload_timeouts`, `observability.transcripts` and `session.limits.timeout` have no effect. They still load, and v0.10.0 removes them.
- Delete commands in an interactive terminal now ask for confirmation. Use `--yes` to skip the question.
- A project `.env` file no longer changes `COMPOZY_HOME` of the daemon. Set the variable in the environment that starts CompozyOS.
- A new dynamic job pauses after 5 failed runs in a row. Set `--failure-limit 0` to keep the earlier behavior. Existing jobs do not change.
