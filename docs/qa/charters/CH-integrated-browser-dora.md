# CH-integrated-browser-dora — Check engine setup and consent before import.

```yaml
charter:
  id: CH-integrated-browser-dora
  mission: "Check engine setup and consent before import."
  mode: charter-with-tour
  persona:
    name: Dora
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-bind-import-consent, BR-browser-prepare-engine]
  tour: Feature Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Check tab limits and scope errors."
      - "Compare disabled import with unavailable import."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
