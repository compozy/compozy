# CH-integrated-browser-bruno — Keep workspace pages independent across navigation and runtime changes.

```yaml
charter:
  id: CH-integrated-browser-bruno
  mission: "Keep workspace pages independent across navigation and runtime changes."
  mode: charter-with-tour
  persona:
    name: Bruno
    device: desktop
    network: wifi-fast
    locale: en-US
  journey: J-integrated-browser
  scenarios: [BR-browser-open-worktree-server, BR-browser-resolve-login, BR-browser-restore-window, BR-browser-switch-runtime, BR-browser-use-page-files]
  tour: Multi-Tab Tour
  time_box_minutes: 60
  guidance:
    must_try:
      - "Open two pages and restart the daemon."
      - "Check terminal links, device controls, and login prompts."
    must_avoid:
      - "Do not use personal cookies, paid services, or real payment data."
```
