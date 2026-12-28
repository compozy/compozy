---
title: The Spec Cycle panel opens for spec runs
type: fix
---

A `spec_conductor` session could not attach its spec directory. The call failed with "invalid session
annotation", so the **Spec Cycle** panel never appeared. The attach now succeeds for conductor,
implementer and reviewer sessions. You still get the alert when a conductor stops before it delivers.
