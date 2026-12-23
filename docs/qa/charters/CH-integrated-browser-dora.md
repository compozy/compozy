# CH-integrated-browser-dora — Check engine setup and the import of Chrome logins.

```yaml
charter:
  id: CH-integrated-browser-dora
  mission: "Check engine setup and the import of Chrome logins."
  mode: charter-with-tour
  persona:
    name: Dora
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-import-chrome-logins, BR-browser-bind-import-consent, BR-browser-prepare-engine]
  tour: Feature Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Check tab limits and scope errors."
      - "Import synthetic Chrome logins, pause the sync and remove the logins."
      - "Compare a disabled import with an unsupported computer."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
