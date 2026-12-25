# J-operate-integrated-terminal — Work in a supervised terminal and keep agent reports distinct

An operator opens a real terminal, works in it, leaves and returns without losing the process, and
can always tell that supervised runtime activity apart from command output an agent ran internally.

```mermaid
flowchart TD
  A1[Entry: Terminal app] --> B[Open a terminal in the current profile]
  A2[Entry: terminal block in a session] --> C{Supervised or agent-internal?}
  B --> D[Type and observe live output]
  C -->|supervised| D
  C -->|agent-internal| R[Render plain command output with no terminal chrome]
  R --> R1[Side effect: no terminal, journal row, recording, or hook event is created]
  D --> N[Search scrollback, follow a file link, or review a paste]
  N --> D
  D --> I{Input requested?}
  I -->|no| D
  I -->|private| P[Focus the protected field and answer or decline]
  I -->|ordinary| D
  P --> D
  D --> E[Hide the window or detach while the process keeps running]
  E --> F[Reopen the app and reconnect from the last acknowledged sequence]
  F --> S{Stream gap?}
  S -->|yes| T[Apply modes, snapshot, and newer frames before enabling input]
  S -->|no| G{Terminal still running?}
  T --> G
  G -->|yes| D
  G -->|exited| H[Read the final output and exit state]
  H --> Z[True end: terminal state, journal, window list, and session transcript agree on what was supervised]
  H -->|failed command| Q[Review command, exit code, and available output]
  Q -->|cancel| H
  Q -->|choose session| R2[Editable session draft. No message sent]
  R2 --> Z
  H -->|restart shell| B
  D -.->|close| A{Verified idle?}
  A -->|yes| V{Still idle at the same revision?}
  V -->|yes| Z
  V -->|changed| D
  A -->|busy or unknown| X1{Confirm termination?}
  X1 -->|cancel| D
  X1 -->|confirm| Z
  E -.->|operator does not return| X2[Abandon: detached lifetime policy remains authoritative]
```

```yaml
journey:
  id: J-operate-integrated-terminal
  name: "Work in a supervised terminal and keep agent reports distinct"
  value_statement: "I can leave and return to terminal work without losing it, and I never mistake an agent's internal command output for a terminal I can control."
  personas: [Marina, Ada]
  entry_points:
    - url: "Terminal app and terminal blocks in a session transcript"
      origin: in-app-nav
    - url: "Agent-internal command output in the transcript"
      origin: agent
  actions:
    - step: 1
      verb: "Open a terminal in the current profile"
      expected_observable: "The window names the owning profile and becomes writable as soon as its interactive stream is attached, regardless of other participants."
    - step: 2
      verb: "Run work, detach, and return"
      expected_observable: "Output resumes without duplicated or missing acknowledged bytes and the process keeps its identity."
    - step: 3
      verb: "Inspect agent-internal command output"
      expected_observable: "It renders as plain command output with no terminal chrome and creates no supervised terminal state."
    - step: 4
      verb: "Inspect the active command, request input, and try to close the window"
      expected_observable: "A verified prompt closes directly. Unverified activity asks for confirmation. A stale revision preserves the window."
    - step: 5
      verb: "Review a failed command and add the edited quote to a session"
      expected_observable: "The chosen draft contains the reviewed text. No message or private answer reaches a provider."
    - step: 6
      verb: "Let the terminal exit and re-read its state"
      expected_observable: "The final output, exit reason, journal, and retained window state agree after a fresh load."
  goal:
    observable: "Supervised terminals remain resumable and agent reports remain inert across the session transcript, Terminal app, journal, and window catalog."
    side_effects: [terminal-created, stream-attached, journal-written, terminal-exit-retained]
  true_end_state: "A fresh read shows one coherent supervised lifecycle, while agent-internal command output appears solely in the conversation and leaves terminal storage empty."
  exit:
    natural: "The operator closes the finished terminal or continues work in the resumed one."
  abandonment:
    - at_step: 2
      how: "Switch to another tab or desktop, or detach the viewer, while the command is still running."
      resume: "Reopen the Terminal app and attach to the same terminal from the current stream cursor."
  crosses: [terminal-runtime, session-transcript, journal, recordings, profile-scope, WebSocket-stream]
```

qa-impact: 2026-11-13 window-tabs-split S10. Minimize was retired with tabs and splits; the
abandonment now leaves the Terminal window in a background tab or on another desktop instead of
minimizing it. Walk with ET-terminal-stream-resilience step 9.
