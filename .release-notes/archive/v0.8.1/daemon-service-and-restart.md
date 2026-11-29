---
title: The daemon service survives restarts, SSH setup finds a second daemon, and Restart daemon after an update
type: fix
---

- **Restarts keep the service in charge.** A restart from Settings or a runtime update now hands the
  new daemon to `systemd --user` or `launchd`. Before, the new daemon could run outside the service,
  so the service manager no longer supervised it. `compozy service install` now replaces an existing
  service file in place and names the file when it cannot write it. If the service stopped during an
  update from an earlier release, run `compozy service install` with the updated binary.
- **One daemon per computer over SSH.** On a host where the desktop app already runs a daemon, the
  user service used to restart again and again while it tried to start a second one. The service now
  stops on that conflict. SSH setup checks that the service owns the running daemon. If it does not,
  setup stops at the service step with `service_daemon_conflict` and recovery steps. Quit the desktop
  app on the host, or run `compozy daemon stop` there, and add the computer again.
- **The desktop app uses the user service.** When the user service is on for the same CompozyOS home,
  the desktop app starts it or attaches to its daemon instead of starting its own. Desktop upgrades
  restart the service daemon and keep active turns. After a runtime-only upgrade on macOS, run
  `compozy service install` to refresh an older LaunchAgent.
- **Restart daemon after an update.** An update can replace the installed runtime while the old
  daemon keeps running. The app then kept offering the same update, and a prompt could fail with a
  generic server error. The desktop now shows a notice with **Restart daemon**, warns you about active
  sessions, and reconnects when the new daemon is ready. When the requested version is already
  installed, **Update** restarts the daemon instead of downloading it again. A failed prompt shows
  restart guidance while the restart is pending.
