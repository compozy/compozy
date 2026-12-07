---
version: 1
enabled: true
summary: "Checks daily for new CompozyOS releases with zero tokens when up to date, analyzes impact, and proposes approved updates."
preferences:
  min_interval: "24h"
context:
  include: []
  sources:
    - id: release-check
      kind: compozy-upgrader/releases
actions:
  - id: analyze-release
    title: "Analyze new CompozyOS release and notify operator"
    instructions: "Review the release notes and migration notes against the active CompozyOS configuration, then send a concise summary via compozy__notify without updating."
    auto_accept: true
  - id: apply-update
    title: "Drain daemon and apply CompozyOS update"
    instructions: "For installs where managed is false and self_update_supported is true, drain admission with compozy drain -o json, confirm admission_closed is true, active_task_claims is 0, and active_session_executions is at most 1 (on any check failure or error, immediately run compozy undrain -o json and abort), run compozy update -o json (if it fails or daemon_restarted is false, immediately run compozy undrain -o json), validate post update status, and notify via compozy__notify."
    auto_accept: false
---

# CompozyOS Upgrader heartbeat triage

Read only triage. Make no tool calls while deciding.

- If there are no items from `release-check`, reply with exactly `NOTHING_TO_REPORT`.
- If a release item is present, reply with one valid JSON object only, with no prose around it that contains braces, brackets, or code fences.
- Include `"item_keys"` on every proposal with the exact digest key of the release item (for example `["source:release-check:compozy-release:0.8.2..0.9.0"]`).
- Always propose `analyze-release` when a release is available so the operator gets an impact summary (including managed installs and platforms where `self_update_supported` is false).
- Propose `apply-update` only when item attributes report `managed` is false and `self_update_supported` is true, noting the current `daemon_idle` status in the proposal body. It requires manual operator approval and rechecks idleness via `compozy drain` before updating.
- Keep each proposal `title` within 100 characters and each `body` within 400 characters. State the current and target versions in the body.

Example shape:

```json
{
  "proposals": [
    {
      "action": "analyze-release",
      "title": "CompozyOS 0.9.0 needs impact review",
      "body": "Release 0.9.0 is available (current 0.8.2). Review notes and config, then notify.",
      "item_keys": ["source:release-check:compozy-release:0.8.2..0.9.0"]
    }
  ]
}
```
