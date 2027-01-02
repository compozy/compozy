---
title: Always-on agents start fast and continue longer
type: feature
---

**Start without a prompt.** A new profile sees short tasks on **Home**. Choose one and check its input, model and limits before it runs.
You can also bring an agent from Hermes, OpenClaw or OpenBot. The preview shows what enters and what stays out. Imported routines stay paused.

**Run work only when something changes.** A schedule can check a file, a public address or an extension first. It starts the job only after a change.
New triggers watch a file or the new issues of a GitHub repository. Add rules to ignore events. Open **Discarded events** to run one anyway.
In **Then run**, link an approved action to a quiet check.

**See one card for each day.** **Today** in the companion panel joins the scheduled reports of the agent. New items come first.
If you ignore a type of proposal, the agent waits longer before it shows that type again.

**Get agent notices on your phone.** In the phone app, open **Settings → Notifications** and turn on **Agent notices**. The switch starts off.
Questions and approvals go first, and routine notices wait until quiet hours end. When you see a notice on the computer, its phone alert stops.
Only the default profile sends these notices. You need the current phone app.

**Keep long work in motion.** Send `/goal` in the main chat. The Goal runs in a linked session while you continue to talk to the agent.
An always-on agent can also lead a Swarm within its own limits.
Add **Reserve models** to an agent. At a long provider limit, the session continues with the next model and returns after the reset.

**Check what the agent did.** **Deliveries** lists files and pull requests. It separates confirmed items from items that only the agent reported.
In **Memory**, each change has its author and an **Undo**. A follow-up names the answer that it expects and quotes an answer that is not sufficient.
If a check cannot read a source, the report names the read that failed.

**Move an agent to another computer.** Open the agent menu and select **Move to another computer**. The plan shows what moves, what stays and what to finish first.
The agent keeps its memory, schedules, triggers and pending work, and its usage limits continue. Sign in and add secrets again on the other computer.
If that computer is lost, remove it from your account and use **Restore here**. This needs Compozy Pro and the current version on both computers.

**Desktop apps, off by default.** You can permit one agent to read or control one app on the same computer. Turn on the access in **Settings → Desktop apps**.
You can stop the agent at any time. The access needs macOS, Windows x64 or Linux x64 with X11, and a current CompozyOS desktop app.
On a Mac, app control comes only after the desktop release that accepts both Apple teams. Install that release before this one.

**What behaves differently.**

- A provider limit of 15 minutes or more now selects the next reserve model. Earlier versions always waited. Agents without reserve models still wait.
  To keep the earlier behavior, set `session.provider_fallback.on_limit` to `false`.
- A scheduled check with a failed read no longer ends in silence. It tries up to three times and then reports the failure.
- Each agent sends up to six notices per day. The day card keeps the others, and `compozy__notify` returns `held-daily`. Questions, approvals and failures have no limit.
  To remove the limit, set `agents.always_on.notices_per_day` to `0`.

**Migration notes.** [Make a backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
The upgrade keeps your agents, schedules, follow-ups, memory and open Swarms. Older binaries cannot open the upgraded databases.
**Deliveries** includes earlier pull requests with a number. It lists files only from the upgrade.
API clients can receive `goal_on_instance_main` only from older daemons. The code leaves the clients in v0.10.0. Use the linked Goal.
