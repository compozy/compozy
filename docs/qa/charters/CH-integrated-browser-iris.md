# CH-integrated-browser-iris — Verify remote viewing and control after a disconnect.

```yaml
charter:
  id: CH-integrated-browser-iris
  mission: "Verify remote viewing and control after a disconnect."
  mode: charter-with-tour
  persona:
    name: Iris
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-reconnect-remote-viewer]
  tour: Network Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Check a viewer ticket."
      - "Check operator input after reconnection."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
