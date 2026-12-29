---
title: Review project changes in Settings
type: highlight
---

Open **Settings → General → Project approvals** to inspect each change and its source.
Allow or revoke it without a restart. **Settings → Hooks** also shows which commands need approval.

Existing projects keep working. The first upgrade approves their current declarations once.
New clones need review. Saving a declaration in CompozyOS approves the change you made.
CompozyOS records each approval only for the current profile and requests it again in profiles you create later.

Waiting hooks cannot run. Other waiting values for agents, permissions, providers and roles stay active for this release.
**From v0.9.0, those values also need approval before they take effect.**

In User scope, Accept edits and Auto-review allow routine home folder edits.
CompozyOS asks before changes to sensitive locations unless an explicit rule applies. It blocks direct ACP writes there.
