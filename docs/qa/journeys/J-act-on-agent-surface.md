# Act on an agent surface

```mermaid
flowchart TD
  A[Open a session] --> B[Agent publishes a surface]
  B --> C[Edit an input and activate an action]
  C -->|accepted or queued| D[Observe the action result]
  C -->|stale or invalid| E[Read error and request a fresh surface]
  E --> B
  D --> F[Reload the session]
  F --> G[Confirm the correct surface and action history survive]
  B -.->|leave without acting| H[Return later and inspect the persisted surface]
  H --> C
```

```yaml
journey:
  id: J-act-on-agent-surface
  name: Act on an agent surface
  value_statement: "A person can safely interact with an agent's durable session surface."
  personas: [Théo]
  entry_points:
    - url: Web session timeline
      origin: in-app-nav
  actions:
    - step: 1
      verb: Open a session and inspect a published surface
      expected_observable: The surface appears alongside the agent's response.
    - step: 2
      verb: Edit an input and activate an action
      expected_observable: Queue state or a recoverable error is visible.
    - step: 3
      verb: Reload the session
      expected_observable: The current surface and action history remain consistent.
  goal:
    observable: The intended action reaches the session once and its result is visible.
    side_effects: [session-input-enqueued, transcript-updated]
  true_end_state: The correct surface and action result remain consistent after reload.
  exit:
    natural: Continue the session or leave with a durable result.
  abandonment:
    - at_step: 1
      how: Leave without activating the action.
      resume: Reopen the session and inspect the persisted surface.
  crosses: [agent-tools, daemon, session-queue, transcript, web]
```
