# J-session-collaboration — Send a session message and receive its reply

An agent asks another session for help, keeps the sender attribution through every delivery mode,
and receives the consuming turn reply and a follow-up if the target still has work.

```mermaid
flowchart TD
    A[Agent sends to another session] --> B{Target busy?}
    B -->|no| C[Direct delivery]
    B -->|yes| D[Queue, steer, or interrupt]
    C --> E[Consuming turn settles]
    D --> E
    E --> F{Sender available?}
    F -->|yes| G[Consuming turn reply]
    F -->|stopped or full queue| H[Persist fired watch and retry]
    H --> G
    G --> J{Wake-producing work remains?}
    J -->|yes| K[Interim reply and outstanding watch]
    K --> L[One follow-up when target settles]
    J -->|no| M[Reply watch delivered]
    D -->|target deleted or archived| I[Unknown reply]
```

```yaml
journey:
  id: J-session-collaboration
  name: "Send a session message and receive its reply"
  value_statement: "I can ask another agent for help and receive its answer and any follow-up, with truthful attribution and delivery status."
  personas: [Dora]
  entry_points:
    - url: "native compozy__session_prompt"
      origin: in-app-nav
    - url: "Web session transcript, messages drawer and input queue"
      origin: in-app-nav
  actions:
    - step: 1
      verb: "Send from session A to B with notify_on_complete"
      expected_observable: "The result identifies the message and reply watch; B sees A as the sender."
    - step: 2
      verb: "Exercise direct, queued, steer, and interrupt delivery"
      expected_observable: "Origin survives admission and consumption. The messages drawer shows the recorded delivery result."
    - step: 3
      verb: "Settle the consuming turn"
      expected_observable: "A receives one bounded reply with the consuming turn's outcome and answer."
    - step: 4
      verb: "End the consuming turn with a monitor pending, then settle on a monitor wake"
      expected_observable: "A receives an interim reply and one follow-up. The original watch stays outstanding between them."
    - step: 5
      verb: "Repeat across failed sends, sender resume, and daemon restart"
      expected_observable: "Same-key retries preserve watch identity; deferred delivery and recovery do not duplicate replies."
  goal:
    observable: "A reads the reply and any follow-up. The target's history retains the attributed input."
    side_effects: [prompt-admission, attributed-input, reply-watch, reply-wake]
  true_end_state: "The final reply is visible to A and the delivered watch leaves waiting status."
  exit:
    natural: "The requesting agent consumes the reply and continues its task."
  abandonment:
    - at_step: 3
      how: "The sender stops before the target settles."
      resume: "Resume the sender; its persisted fired watch delivers once."
    - at_step: 2
      how: "The target is deleted or archived before consuming the input."
      resume: "The sender receives unknown and can inspect history before deciding whether to retry."
  crosses: [native-tool-registry, prompt-admission, input-queue, transcript, reply-watch-store, workspace-isolation]

design_reference:
  screens: [marks, drawer, answer-quoted, live-drawer, long-drawer]
  design_note: "See COPY.md §6, Session Message Terms."
  truthful_ui_checks:
    - "Attribution comes from stored origin, never authored message text."
    - "A mark opens the exchange in record order. The drawer distinguishes a recorded question from context."
    - "The mark counts failed sends. The drawer shows the recorded error or reply outcome."

e2e_backbone:
  runtime: [RT-session-message-origin, RT-session-message-reply, RT-session-message-reload]
  web: [ET-web-session-message-card]
  integration:
    - "TestSessionMessageOriginDaemonIntegration and TestSessionMessageOriginResponseBeforeReceiptIntegration"
    - "TestReplyWatchDaemonIntegration, TestReplyWatchNativeIntegration, and TestReplyWatchCrashIntegration"
  followups:
    - "Walk the drawer with real providers in both languages after integration."
```

Automated backend evidence belongs to the session reply/origin, global queue/admission, transcript,
and daemon integration suites. Web and real-provider execution remains part of the integrated QA
run; this journey does not claim that run is complete.
