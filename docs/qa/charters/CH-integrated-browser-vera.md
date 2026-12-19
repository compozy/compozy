# CH-integrated-browser-vera — Keep accounts and Vault data in the selected workspace.

```yaml
charter:
  id: CH-integrated-browser-vera
  mission: "Keep accounts and Vault data in the selected workspace."
  mode: charter-with-tour
  persona:
    name: Vera
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-guard-navigation, BR-browser-isolate-accounts, BR-browser-restrict-vault-fill]
  tour: Multi-Tab Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Use separate profiles and private tabs."
      - "Confirm the origin rules and clear the test account."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
