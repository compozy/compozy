# J-rewind-conversation — Return to an earlier checkpoint

A returning session user abandons a mistaken conversational and optional file path without creating a second session. They choose an earlier durable user message via **Rewind to here** or the `/rewind` checkpoint picker (or use **Edit message** to revise and resend), review the impact preview, optionally stop an active turn and restore workspace files from the daemon-owned shadow Git checkpoint when the checkout is isolated, return the active transcript to the prefix before that checkpoint, and continue with fresh provider context. Rewinding via **Rewind to here** or `/rewind` leaves the composer clean and offers a conditional **Copy discarded prompt** toast; repeated rewinds remain available across archived gaps, and discarded suffixes remain available only through explicit archived event reads.

```mermaid
flowchart TD
    A[Open a user session (idle or streaming)] --> B[Choose Rewind to here or open /rewind picker]
    B --> C[Inspect preview: conversation impact and optional file diff]
    C --> D[Confirm Rewind (or Stop and rewind)]
    D --> E[Archive selected message and active suffix; optionally restore files]
    E --> F[Restart same session with fresh provider context]
    F --> G[Reload retained transcript with clean composer and receipt toast]
    G --> H[Continue conversation or rewind again to an earlier checkpoint]
    H --> I[Refresh and confirm the new path persists]
    E --> J[Read discarded suffix with archive=archived]
```

```yaml
journey:
  id: J-rewind-conversation
  name: "Return to an earlier checkpoint"
  value_statement: "A user can abandon a mistaken multi-turn path in place, optionally restore isolated workspace files, repeat rewinds across archived gaps, and continue from fresh provider context."
  personas: [Théo, Ada]
  entry_points:
    - url: "Web session thread message actions (Rewind to here / Edit message)"
      origin: direct
    - url: "Web composer /rewind command & command palette (session.rewind)"
      origin: direct
    - url: "CLI: compozy session checkpoints / compozy session rewind"
      origin: direct
    - url: "HTTP/UDS: GET .../checkpoints, POST .../rewind/preview, POST .../rewind, POST .../checkpoints/recover"
      origin: direct
  actions:
    - step: 1
      verb: "Choose a durable user message via Rewind to here or the /rewind checkpoint picker"
      expected_observable: "Rewind to here is offered on durable user messages (including attachment-only messages) even after prior rewinds and during active runs/decisions when no queued inputs block it; /rewind lists searchable checkpoints."
    - step: 2
      verb: "Inspect the preview and confirm the rewind"
      expected_observable: "The confirmation shows discarded turns/messages, optional Conversation + Files mode with paged diff when the checkout is isolated (or fail-closed shared-checkout / hidden-conflict explanation), and Stop and rewind when a turn or open decision is active."
    - step: 3
      verb: "Inspect the restarted conversation"
      expected_observable: "The same session id shows only the retained prefix, the composer stays clean/untouched (with a conditional Copy discarded prompt receipt toast), selected workspace files are restored when chosen, and the transcript fence advances."
    - step: 4
      verb: "Continue the conversation or trigger a second rewind"
      expected_observable: "The response uses the retained prefix and fresh provider context, never the archived suffix; repeating rewind to an earlier checkpoint succeeds without archive-gap refusal."
    - step: 5
      verb: "Refresh and inspect archived events through a structured surface"
      expected_observable: "The new path survives refresh; default history excludes discarded events, while archive=archived returns every discarded suffix for audit."
  goal:
    observable: "The same session continues from the selected checkpoint with a persisted new path, optional isolated file restoration, and an explicit archived audit trail."
    side_effects: [conversation-suffix-archived, optional-workspace-files-restored, provider-context-restarted, transcript-fence-advanced]
  true_end_state: "The retained prefix and replacement path are active after refresh; the discarded suffix is absent from default reads and present only in explicit archived reads."
  exit:
    natural: "The user continues the corrected conversation in the same session."
  abandonment:
    - at_step: 2
      how: "Cancel the confirmation."
      resume: "The transcript, files, and composer remain unchanged."
  crosses: [Web, CLI, HTTP, UDS, native-tool, session-store, shadow-git-store, ACP-runtime, SSE]
```
