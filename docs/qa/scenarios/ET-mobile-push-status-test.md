---
id: ET-mobile-push-status-test
area: ET
title: Inspect push status and send a test push from the CLI, HTTP, and native tools
persona: Ada
journey: J-operate-from-phone
expected: "`compozy remote status --json`, `GET /api/remote`, and `compozy__remote_status` return the same `push` object with `enabled`, `preview`, `recipients`, `unattested`, `backlog`, `last_event_at`, and `last_error`. `compozy remote push test`, `POST /api/remote/push/test`, and `compozy__remote_push_test` wait up to 10 seconds and return one stage per phone; the CLI exits 0 only when a push service accepted the test. `push_no_recipients`, `push_disabled`, `push_route_off`, and `device_not_found` return their codes. `remote.push.preview` rejects other values. Hooks observe `remote.push.sent` and `remote.push.failed` without text."
entry_points: compozy remote status; compozy remote push test; compozy remote devices list --json; compozy account devices list --json; GET /api/remote; POST /api/remote/push/test; compozy__remote_status; compozy__remote_push_test; compozy config set remote.push.*; hooks
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-push-notifications; ET-compozy-native-tool-invocation
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-009, US-024):

1. After the ET-mobile-push-notifications walk, `compozy remote status --json` shows
   `push.last_event_at` set and `last_error: null`. Compare with `GET /api/remote` and
   `compozy__remote_status`: the `push` objects match.
2. Run `compozy remote push test`. Each phone shows "{computer} · Test notification". The output has
   one line per phone and "N of M phones: the push service accepted the test notification." Exit 0.
3. Run `compozy remote push test --device <id> --json`. The result has `event_id` and one entry with
   `stage: provider_accepted` and `preview: encrypted`. Call `POST /api/remote/push/test` and
   `compozy__remote_push_test` with the same `device_id`: same shape.
4. Check each error alone and restore the state after it. Each CLI test exits 1.
   - Sign out every phone: `push_no_recipients`. Sign in again.
   - Run `compozy config set remote.push.enabled false`: `push_disabled`, and `push.enabled` is
     false. Set it to `true` again.
   - Run `compozy remote cloud-route disable`: `push_route_off`. Enable it again.
   - Run `compozy remote push test --device dev_unknown`: `device_not_found` (404 over HTTP).
5. Run `compozy config set remote.push.preview everything`: "remote.push.preview: must be one of
   full, title, none". Set `title`: `push.preview` changes without a daemon restart.
6. `compozy account devices list --json` returns an array that lists the phone with
   `"kind": "mobile"`. `compozy remote devices list --json` lists it after its first connection with
   `kind`, `platform`, `model`, and `scopes: ["sessions:operate"]`. Use the recipe "Cut the control
   link": `platform` and `model` are empty and `kind` stays.
7. Try `compozy remote devices scopes <phone> --set sessions:operate,terminal:operate`: exit 1 with
   `scope_not_allowed_for_device_kind`, and nothing changes.
8. Use the recipe "Record push hooks". Send a test and read `/tmp/push-hook.jsonl`. To record a
   failed event on staging, set the phone's `token` in `push_registrations` to an invalid value and
   send a test. Then reopen the app so that it registers again. The payload has `event_id`, `kind`,
   `session_id`, `device_count`, and `state`, and no title or body.

### Relay contract refusal

1. Configure a test relay to reject requests with `expires_at` with HTTP 400 and `invalid_request`.
2. Trigger a permission request. Run `compozy remote status` in English and Brazilian Portuguese.
3. Check that both messages identify the format refusal and recommend a check for `expires_at` support.
4. Compare `push.last_error` across the JSON, HTTP and native tool responses from step 1 of the main walk.
   Check for code `invalid_request`, a timestamp and guidance without request content.
5. Run `compozy remote push test`. Confirm that the successful test leaves the error visible.
6. Restore relay support for `expires_at`. Trigger a new permission request.
7. Confirm that the relay accepts the notification and `push.last_error` returns to `null`.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
