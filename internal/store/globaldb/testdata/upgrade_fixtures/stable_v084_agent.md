---
name: legacy-worker
provider: claude
tools:
  - compozy__task_read
  - compozy__task_create
  - compozy__session_list
toolsets:
  - compozy__tasks
  - compozy__autonomy
  - compozy__sessions
hooks:
  - name: agent-safety-pre-claim
    event: task.run.pre_claim
    mode: sync
    command: /bin/true
  - name: agent-task-run-done
    event: task.run.completed
    mode: async
    command: /bin/true
  - name: agent-coordinator-decision
    event: coordinator.decision
    mode: async
    command: /bin/true
  - name: agent-surviving-retired-matcher
    event: turn.end
    mode: async
    command: /bin/true
    matcher:
      task_id: task-standalone-completed
---

You are a saved v0.8.4 worker agent definition carrying retired Task tools, toolsets, hooks, and matchers.
