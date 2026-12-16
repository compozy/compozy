# CH-agent-surface-action: Act on a durable agent surface

```yaml
charter:
  id: CH-agent-surface-action
  mission: "Check that an agent surface leads to a safe, durable action and a truthful result."
  mode: scenario-based
  persona:
    name: Théo
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-act-on-agent-surface
  scenarios: [RT-agent-surface-action]
  tour: Feature Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Edit and submit an action, then reload the session."
      - "Cancel a queued action and retry after a stale revision."
      - "Use keyboard navigation and inspect the action state."
    must_avoid:
      - "Treating a queued action as a completed result."
```
