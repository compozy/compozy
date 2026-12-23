# J-integrated-browser — Review a workspace page with an agent

An operator reviews a test application with an agent. They share control, send visual feedback and keep evidence that works offline.
Use two disposable projects, User, two CompozyOS profiles and synthetic accounts.
Open Start from All Projects. Compare the badges, servers, pending requests and Journal with each project.
Enter an address and verify User owns the tab. Open a project server and verify the project owns that tab.
Repeat the login in the shared browser profile. Check isolation on another computer and in an Incognito tab.

```mermaid
flowchart TD
  A[Open Browser beside a session] --> C[Choose a development server and browser profile]
  B[Start an unattended run] --> C
  C --> D{Engine and access available?}
  D -->|No| E[Review setup or permission error]
  E -->|Retry after correction| C
  D -->|Yes| F[Inspect page and control owner]
  F --> G{Login needed?}
  G -->|Yes| H[Open Needs you and take control]
  H -->|Cancel| I[Agent receives cancellation and stops]
  H -->|Done signing in or Import from Chrome| J[Agent reads a fresh snapshot]
  G -->|No| J
  J --> K[Exercise the page and observe errors]
  K --> L{Operator present?}
  L -->|Yes| M[Send an annotation to the target session]
  M --> N[Review the attachment and journal]
  L -->|No| O[Register a browser monitor and leave the tab open]
  O -->|Wake| F
  M -.->|Cancel preview| P[Revert styles and discard the draft]
  P --> F
  N --> Q{Persistent tab?}
  Q -->|Yes| R[Close the tab and export the workspace journal]
  R --> S[Read the archive and images offline]
  Q -->|No| T[Close the tab and verify no browser history remains]
```

```yaml
journey:
  id: J-integrated-browser
  name: "Review a workspace page with an agent"
  value_statement: "I can supervise a page, interrupt input and keep evidence without exposing another CompozyOS profile’s account."
  personas: [Bruno, Ada, Marina, Iris, Dora, Vera, Ana]
  entry_points:
    - url: "Browser in the dock or session split"
      origin: in-app-nav
    - url: "compozy browser open"
      origin: cli
    - url: "compozy__browser_open"
      origin: agent
  actions:
    - step: 1
      verb: "Select a workspace page and browser profile"
      expected_observable: "The tab identifies the correct server, runtime and browser profile."
    - step: 2
      verb: "Inspect the page and complete any login handoff"
      expected_observable: "Only the active driver can send input. The agent receives one login outcome."
    - step: 3
      verb: "Exercise the page and send feedback or register a monitor"
      expected_observable: "The intended session receives the annotation or a wake without Vault values."
    - step: 4
      verb: "Close the browser tab and inspect the workspace journal"
      expected_observable: "Persistent evidence remains readable offline. Incognito browsing leaves no journal entry."
  goal:
    observable: "The operator can verify the result after the original browser tab closes."
    side_effects: [browser-tab-opened, control-transferred, session-feedback, journal-export]
  true_end_state: "The intended session retains its feedback. The tab owner retains the evidence. Other CompozyOS profiles remain separate."
  exit:
    natural: "Close the test tabs and inspect the exported evidence offline."
  abandonment:
    - at_step: 2
      how: "Cancel a login request."
      resume: "Check the canceled outcome before requesting another handoff."
    - at_step: 3
      how: "Cancel a style preview or leave a monitored tab unattended."
      resume: "Inspect the original page styles or return to the live tab after the wake."
  crosses: [workspace, profile, desktop, terminal, session, vault, hooks, loops, remote, extensions]
```
