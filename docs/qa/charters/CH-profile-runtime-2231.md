# CH-profile-runtime-2231: Verify the remembered profile's runtime

```yaml
charter:
  id: CH-profile-runtime-2231
  mission: "As Ada, select and switch profiles and verify agent runtime against profile configuration, including default and recovery after a lookup failure."
  mode: charter-with-tour
  persona:
    name: Ada
    device: desktop CLI
    network: local
    locale: en-US
  journey: J-operate-profiles
  scenarios: [ET-profile-selection-precedence]
  tour: Feature Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Compare config and effective runtime after selecting and switching profiles without restarting."
      - "Check no selection, default, explicit resource scope, workspace precedence, and recovery after lookup error."
    must_avoid:
      - "Do not change the operator's home or claim unobserved fault recovery."
```
