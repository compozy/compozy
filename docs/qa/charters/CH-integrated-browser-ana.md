# CH-integrated-browser-ana — Check that a reader can inspect a tab without changing it.

```yaml
charter:
  id: CH-integrated-browser-ana
  mission: "Check that a reader can inspect a tab without changing it."
  mode: charter-with-tour
  persona:
    name: Ana
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-limit-extension-access]
  tour: Feature Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Read a snapshot with narrow permissions."
      - "Verify that the extension cannot save or change the page."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
