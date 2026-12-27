---
id: ET-mobile-operation-boundary
area: ET
title: A phone credential reaches only the mobile operation sets
persona: Dora
journey: J-operate-from-phone
expected: "A remote session whose device kind is `mobile` reaches only the computer mobile operation set with strict request-field allowlists; other routes return `operation_not_allowed_for_device_kind`, extra fields return `field_not_allowed_for_device_kind`, a runtime change that would remove a permission limit returns `runtime_change_widens_permissions`, and non-image uploads return `attachment_type_not_allowed_for_device_kind`. A `mobile` device session reaches only the cloud mobile operation set. A phone manages sessions of the default profile only. It is never admin, holds only `sessions:operate`, revokes only phones, and cannot widen access after a daemon restart."
entry_points: Hosted route with a phone credential (debug harness); computer HTTP routes; cloud /v1 device routes; compozy remote devices scopes; DELETE /v1/devices/{id}
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-computers-status; ET-profile-remote-write-boundary; ET-credential-approval-phone
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (security spot-check on the release candidate; IT-030 and IT-032 own the full router walk):

1. Use the recipe "Call a route as the phone" for steps 1 to 5. Call
   `POST /api/tools/compozy__terminal_exec/invoke` on the computer: 403
   `operation_not_allowed_for_device_kind`. Repeat for a terminal open, a file read, a settings
   write, a label definition edit, a worktree fork, `/api/model-catalog/models`, and a Loop run.
   Rename a session of another profile: 404.
2. Send a prompt with `runtime`: 403 `field_not_allowed_for_device_kind` with field `runtime`.
   Create a session with `workspace_path`: the same error with that field.
   Create a session two times with the same `idempotency_key`: both answers name the same session, and
   the computer has one new session. Send the key with another agent: 409
   `idempotency_conflict`.
   Select a runtime with `runtime.acp_options`: the same error with that field. In a Claude session
   that has the option `mode=plan`, select another provider: 403
   `runtime_change_widens_permissions`, and the runtime of the session does not change. Select
   another Claude model: the change succeeds and the session keeps `mode=plan`.
3. Upload a PDF renamed to `.jpg`: 403 `attachment_type_not_allowed_for_device_kind`, and the
   attachment store has no new file. Reference an attachment of another session in a prompt: 403
   `field_not_allowed_for_device_kind` with field `attachments`.
4. From the phone, call `POST /v1/billing/checkout`, `PATCH /v1/computers/{id}`, and
   `POST /v1/approvals/{id}/decision` on the cloud: each returns 403
   `operation_not_allowed_for_device_kind`.
5. Revoke a desktop device from the phone: 403 `device_kind_not_allowed`. Revoke another phone of
   the account: 204.
6. Restart the daemon while the phone is connected. The phone waits for the control link, then
   reaches the same operation set and nothing more.
7. Make the phone the account's first device, then sign in on a desktop. The desktop becomes admin,
   the phone stays non-admin.

8. Call `GET /api/credentials/source`, `GET /api/credentials/items` and `GET /api/credentials/uses`:
   each returns 403 `operation_not_allowed_for_device_kind`. `GET /api/credentials/requests` and
   `GET /api/credentials/grants` answer for all profiles.
9. Send `POST /api/credentials/requests/{id}/approve` with `proof.webauthn`: 403
   `field_not_allowed_for_device_kind`. Send it with a valid `proof.jws` of another phone: the
   computer refuses it and the request stays open.

QA impact 2026-12-26: steps 8 and 9 added for the password requests of the phone. Not walked.

QA impact 2026-12-25: step 2 now has the `idempotency_key` of a new session. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.

### Return a session to its project folder

1. Use a phone credential for an idle session in the default profile.
2. Send `DELETE /api/workspaces/{ws}/sessions/{id}/worktree` with only one nonempty `expected_worktree_id` query parameter and no body.
3. Check that only a matching binding changes. A stale value returns `session_worktree_conflict`.
4. Repeat with an absent, blank or repeated value, an extra query parameter and an extra body field. Each request must fail.
5. Try another workspace, another profile and a `PUT` request. Confirm that no binding changes.
6. Compare the phone and desktop responses. Only the phone must omit provider capabilities and empty the permission lists.

QA impact 2026-12-26 (#2595). Not walked.

## Credential approval

1. Read credential requests and grants across two profiles. Verify that session management still uses the default profile.
2. Register a phone with `kind=mobile`. Confirm its code on the computer. Repeat the registration with the same challenge and expect refusal.
3. Approve a request on the registered phone. Repeat the proof from another device and expect refusal.
4. Verify that the phone cannot query sources, items or use history. Try a WebAuthn proof and an additional nested field.
5. Remove the phone from the security snapshot. Confirm that its key no longer permits approval.
6. Answer a permission request and a question from an older client. Confirm both decisions arrive once.
