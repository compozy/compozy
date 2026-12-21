# J-audit-terminal-work — Trace terminal work and send trustworthy evidence to a conversation

An operator filters command history, understands approximate boundaries, replays a recording, and
sends a bounded terminal excerpt to a session without losing its source identity.

```mermaid
flowchart TD
  A1[Entry: Terminal Journal] --> B[Read recent command rows]
  A2[Entry: compozy terminal journal] --> B
  B --> C[Filter by actor, time, terminal, and failure]
  C --> D{Rows match?}
  D -->|none under filters| D1[Show a filtered miss, not an empty-project claim]
  D -->|yes| E[Open one exact or approximate command boundary]
  E -->|review failed command| P{Read authorized?}
  P -->|denied| X3[Keep the composer unchanged]
  P -->|allowed| Q[Edit command and status with the available sanitized tail]
  Q -->|cancel| X3
  Q --> U[Select the current, existing, or new session]
  U -->|add to draft| K
  E --> F{Recording available?}
  F -->|yes| G[Replay from the owning profile and return to the row]
  F -->|no| H[Read retained bounded scrollback]
  G --> I[Select a bounded line range]
  H --> I
  I --> J[Stage the terminal context block in the active session composer]
  J --> K[Side effect: composer contains source terminal, line range, and untrusted marker]
  K -->|operator sends| Z[True end: journal, recording, excerpt, and sent conversation context agree]
  C -.->|operator clears filters| X1[Abandon: return to the unfiltered journal without losing the selected profile]
  I -.->|operator cancels sending| X2[Abandon: composer and conversation remain unchanged]
```

```yaml
journey:
  id: J-audit-terminal-work
  name: "Trace terminal work and send trustworthy evidence to a conversation"
  value_statement: "I can find what ran, replay what happened, and share the exact relevant lines with an agent while keeping the source clear."
  personas: [Dora, Marina]
  entry_points:
    - url: "Terminal Journal, exit bar, and recording player"
      origin: in-app-nav
    - url: "compozy terminal journal and compozy terminal quote"
      origin: direct
  actions:
    - step: 1
      verb: "Filter terminal history"
      expected_observable: "The server query changes, approximate boundaries are labeled, and a filtered miss is distinct from no history."
    - step: 2
      verb: "Replay a retained recording"
      expected_observable: "Playback uses the owning profile, states its retention, and returns to the same journal row."
    - step: 3
      verb: "Select terminal lines or review a failed command"
      expected_observable: "The selection identifies the source. Only an explicit preview request reads a failed command’s sanitized output."
    - step: 4
      verb: "Stage the reviewed quote in the chosen session"
      expected_observable: "The composer receives one removable terminal_context block. No message goes to the provider until the operator sends it."
  goal:
    observable: "History, replay, CLI output, and conversation evidence point to the same terminal command and owner."
    side_effects: [journal-query-issued, recording-read, terminal-context-staged, conversation-message-sent]
  true_end_state: "The sent conversation contains the exact bounded terminal evidence with its source identity, while the journal and recording remain independently re-readable."
  exit:
    natural: "The operator continues the conversation with the terminal evidence attached."
  abandonment:
    - at_step: 4
      how: "Remove the staged quote or leave the session before sending."
      resume: "The conversation remains unchanged; select and stage the terminal range again."
  crosses: [journal, recordings, profile-scope, terminal-scrollback, session-composer, CLI]
```
