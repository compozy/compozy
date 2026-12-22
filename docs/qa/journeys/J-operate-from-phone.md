# J-operate-from-phone — Work with agents from the phone

A Compozy Pro operator installs the CompozyOS phone app, signs in, reaches a computer with the
hosted route on, follows and steers sessions, answers what needs them, and gets encrypted
notifications. A new buyer reaches the same state by buying Pro in the app.

```yaml
journey:
  id: J-operate-from-phone
  name: "Work with agents from the phone"
  value_statement: "Agents stop waiting on a human at a desk, and session content stays between the phone and the computer."
  personas: [Iris, Lea, Dora, Ada, Marina]
  entry_points:
    - url: "App Store / Google Play → CompozyOS"
      origin: direct
    - url: "TestFlight / Play internal testing build"
      origin: direct
    - url: "Needs-you push notification"
      origin: notification
    - url: "compozy remote push test"
      origin: direct
  actions:
    - step: 1
      verb: "Install the app and sign in with Apple, Google, or GitHub"
      expected_observable: "The app shows the account's computers. The account lists a device of kind Phone."
    - step: 2
      verb: "Buy Pro in the store sheet when the account has no Pro"
      expected_observable: "The app shows You have Pro without a restart. The cloud reports source apple or google_play."
    - step: 3
      verb: "Turn on the hosted route on a computer"
      expected_observable: "The setup guide closes and the computer shows Online."
    - step: 4
      verb: "Open a session, send a prompt, stop a turn, or start a session"
      expected_observable: "The transcript streams live and the computer runs the prompt once."
    - step: 5
      verb: "Answer a permission request or question from a notification"
      expected_observable: "The tap opens the exact card. The first answer wins and the session continues."
    - step: 6
      verb: "Sign out, revoke the phone, or delete the account"
      expected_observable: "The phone loses access within the documented bounds and shows the sign-in screen."
  goal:
    observable: "The operator steers agents on every computer from the phone with app lock, end-to-end encryption, and the mobile operation set enforced."
    side_effects: [device-enrolled, push-registered, prompt-sent, interaction-resolved]
  true_end_state: "Sessions on the operator's computers progress from phone input, and the cloud never holds readable session content."
  exit:
    natural: "The operator signs out or keeps the phone signed in behind app lock."
  crosses: [phone app, account, Compozy Cloud, hosted route, APNs, FCM, App Store, Google Play, RevenueCat, CLI, HTTP, native tools]
```

Scenarios: `ET-mobile-*`. Automated coverage: Maestro flows E2E-001 to E2E-012 in `mobile/e2e/` on
EAS Workflows against the staging stack. The scenarios add the real-store and real-push walks that
the simulator flows cannot prove: TestFlight and Play internal testing builds, production APNs and
FCM, store sandbox purchases, and the two store review accounts.

## Shared walk setup

The `ET-mobile-*` scenarios refer to these recipes by name. Use disposable accounts and computers.

**Requests on demand.** From a repository checkout on the test computer, run
`make demo-seed DEMO_HOME=/tmp/northstar DEMO_PORT=47931`. Then run
`make demo-live DEMO_HOME=/tmp/northstar DEMO_LIVE_FLAGS="--live-swarm=false --live-rearm-delay=3m"`.
Set `COMPOZY_HOME=/tmp/northstar` for each `compozy` command on that computer. Sign in, link it with
`compozy remote link`, and enable its hosted route. Keep the live driver running. It holds a permission request in project `launch-hq` ("Pause the
Mexico canary") and a question in `checkout-web` ("Pick the Pix QR layout for small screens"). It
repeats an answered or expired request after 3 minutes. With a real provider, use a session in mode
`approve-reads` and prompt the agent to write a file. A permission request expires after 5 minutes
by default.

**Cut the control link.** This stops the computer's link to Compozy Cloud and keeps its hosted
route. Use a Linux computer. List the cloud addresses with `getent ahosts cloud.compozy.com` (use
the staging host on staging). For each IPv4 address, run
`sudo iptables -I OUTPUT -d <address> -p tcp --dport 443 -j REJECT`. Use `ip6tables` for each IPv6
address. Do not block port 7844. To restore the link, run the same commands with `-D` in place of
`-I`.

**Read push rows.** Use the staging cloud database. Production has no such access for testers.

```sql
SELECT event_id, kind, session_id, request_id, fallback, payload, state, reason, provider_code
FROM push_outbox WHERE device_id = '<phone device id>' ORDER BY created_at DESC LIMIT 5;
```

`payload` is empty after delivery. To see a queued payload, block delivery in staging first or use
the evidence of IT-016.

**Record push hooks.** Create an executable `/tmp/push-hook.sh` that runs
`cat >> /tmp/push-hook.jsonl`. Add this to the computer's global `config.toml`. Confirm it with
`compozy hooks list`.

```toml
[[hooks.declarations]]
name = "record-push-sent"
event = "remote.push.sent"
command = "/tmp/push-hook.sh"

[[hooks.declarations]]
name = "record-push-failed"
event = "remote.push.failed"
command = "/tmp/push-hook.sh"
```

**Call a route as the phone.** The store build has no control for this. Install the EAS
`development` profile build and sign in. In the JavaScript debugger, call
`bridgeFetch(<computer id>)` for a computer route or `cloudFetch(<path>)` for a cloud route. Both
are in `mobile/modules/compozy-bridge`. Without a development build, record the CI evidence of the
named integration test and mark the step as automated.
