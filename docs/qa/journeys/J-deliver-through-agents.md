# J-deliver-through-agents — Deliver a spec and small work by choosing an agent

The operator delivers an approved spec by starting `spec_conductor`, and small work by talking to the
always-on `maestro`. The conductor leads a Swarm. Spec files stay in the
workspace root, and every session reads them by absolute path.

```mermaid
flowchart TD
    A[Entry: session new or always-on main session] --> B{Size of the work}
    B -->|spec with _slices.md| C[spec_conductor creates or reuses the integration worktree]
    C --> D[Ready slices run as Swarm members with separate worktrees]
    D --> E[Swarm wakes the conductor to read the report]
    E -->|not finished| D
    E -->|verified| F[Merge into integration with a Spec-Slice trailer and update _run.md]
    F --> G[Reviewers share integration and write findings files]
    G --> H[Project instructions decide the handoff]
    B -->|small item| I[maestro records a work log entry]
    I --> J[Executor runs in a worktree derived from the entry ID]
    J --> K[maestro verifies and closes the entry with evidence]
    I -.->|never dispatched| L[Heartbeat work_log surfaces the stale entry]
    C -.->|conductor restarted| M[Git history wins over _run.md; no integrated slice repeats]
```

```yaml
journey:
  id: J-deliver-through-agents
  name: "Deliver a spec and small work through agents"
  value_statement: "An operator picks an agent and gets verified, integrated work, with recovery after a restart and no manual procedure."
  personas: [Bruno]
  entry_points:
    - url: "CLI: compozy session new --agent spec_conductor --workspace <workspace> --name <name>"
      origin: direct
    - url: "CLI: compozy agent instance create maestro --workspace <workspace>"
      origin: direct
    - url: "CLI: compozy session prompt <session> <request>"
      origin: direct
  actions:
    - step: 1
      verb: "Start spec_conductor on a spec with slices"
      expected_observable: "One integration worktree exists, and ready slices run in child sessions with confirmed runtimes"
    - step: 2
      verb: "Let slices finish, and interrupt the conductor once"
      expected_observable: "The same lead resumes the Swarm and checks Git history before each merge"
    - step: 3
      verb: "Hand a small item to maestro"
      expected_observable: "An open entry exists before dispatch, and it closes with evidence after verification"
  goal:
    observable: "Integrated branch and closed work log entry, each backed by evidence"
    side_effects: [worktrees-created, child-sessions-created, work-log-updated, run-file-updated]
  true_end_state: "After a daemon restart, sessions, _run.md, work log, and integration history agree, and no slice or entry was delivered twice."
  exit:
    natural: "The operator reads the delivery report."
  abandonment:
    - at_step: 2
      how: "The operator stops watching while slices run."
      resume: "Swarm wakes the conductor when members report."
  crosses: [agent-definitions, session-lifecycle, swarm, worktrees, heartbeat, git]
```
