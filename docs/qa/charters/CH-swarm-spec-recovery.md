# CH-swarm-spec-recovery — Recover spec delivery in the same Swarm

```yaml
charter:
  id: CH-swarm-spec-recovery
  mission: "Verify that an interrupted spec delivery resumes once, with the correct integration checkout and a readable operator record."
  mode: charter-with-tour
  persona:
    name: Bruno
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-deliver-through-agents
  scenarios: [TA-spec-conductor-delivery, ET-swarm, ET-extension-child-sessions, ET-session-panels]
  tour: Interrupt Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Disable Swarm before dispatch. Enable it and assign two dependent slices and one reviewer."
      - "Interrupt the lab daemon after the first merge. Compare the recovered roster, checkout and Git history."
      - "Read the panel in English and Brazilian Portuguese. Check the interrupted turn and notice count."
      - "Compare the final result and retained worktrees with the commit trailers and review."
    must_avoid:
      - "Operator sessions, operator databases and remote publication from the lab."
```
