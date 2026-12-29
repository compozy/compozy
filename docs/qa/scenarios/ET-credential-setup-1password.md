---
id: ET-credential-setup-1password
area: ET
title: Connect a 1Password vault and keep its token private
persona: Dora
journey: J-supervise-agent-terminal
expected: Only the operator can change a connection. Each profile keeps its own token. No generic Vault operation exposes the token or its metadata.
entry_points: Vault → 1Password, compozy credential source, compozy credential list, compozy doctor
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-credential-delivery-terminal
---

Use a disposable profile and test vault. Keep all values and tokens out of the evidence.
Record only the outcome, IDs, counts, and error codes.

1. Move one test item with a one-time password into the vault. Duplicate another such item.
2. Check each result in 1Password. Record whether each operation preserved the one-time password field.
3. Connect a read-only service account in Vault. Compare the vault names and active item counts with 1Password.
4. List the items with `compozy credential list`. List the fields of one item by name and by ID.
5. Confirm that both lists show the same fields and no values. Check a field in a section.
6. Create two items with the same name. Confirm that the name fails and each ID selects the correct item. Repeat with one item that has an accent in its name.
7. Check the unfiltered Vault list. Confirm that it omits the service account token and its metadata.
8. Compare the generic Vault operations for `credentials` and an unknown namespace. Both must fail identically.
9. Attempt a session environment binding, hook, MCP binding, and extension binding to the protected namespace. Each must fail.
10. Confirm that a managed session cannot connect, replace, or disconnect the source.
11. Replace the connection with an expired token. Repeat with a revoked token and an account without vault access.
12. Confirm that each failure preserves the original revision. Check the connection with `compozy credential source status --check`.
13. Connect an account with write permission, then an account with two vaults. Check the warning of each. Restore read-only access with another account.
14. Compare `compozy doctor` with the connection status, approval devices, and hosted route for a phone.
15. Disconnect the profile. Confirm that a second profile keeps its connection and access.
16. Delete the disposable profile. Create a profile with the same name. Confirm that it has no connection.

## CLI recovery

1. Use a disposable computer with two profiles. Connect both profiles and approve access in each.
2. Read each revision with `compozy credential source status -o json`.
3. Try a local reset with a token that 1Password rejects. Confirm that both revisions and all access remain unchanged.
4. Repeat with a valid token and `compozy credential source connect --token-stdin --reset-approvers`.
5. Confirm that only this profile reconnects. Check that all approval devices and access are gone.
6. Run `compozy doctor --only runtime.credentials`. Confirm that the report identifies the missing approval device.

## Vault page

1. Open **Vault → 1Password** without a connection. Check the four steps. Copy each command and run it.
2. Paste a wrong token. Check that the page shows the reason and empties the field.
3. Connect with the correct token. Check the network log: only the request that connects has the token, in its body.
4. Stop the network after you send a replacement. Check that the page sends the token only one time. Check that it tells you to check the connection.
5. Select **Check now** while the computer is offline. Check the warning. Restore the network and repeat.
6. Set up two devices. Check **This device**, the kind, the last use and the hint about a second device.
7. Leave the page open. Start a setup on another device. Check that the new device and its code appear in 10 seconds.
8. Remove one device, then the last one. Check the note about the last device before you confirm.
9. Select **Start again**. Check the list of effects. Use a wrong token first and check that nothing changed. Then use the correct token and set up the first device.
10. Approve a request for 4 hours and let the agent use it two times. Check the fields, the session, the count of uses and the time in **Active**.
11. Select **Revoke**. Check that the next use fails. Check both uses, their destination, the device and the result in **History**.
12. Make more than 50 uses. Select **Show more** with the keyboard. Check that no use is missing or repeated.
13. Open the Vault of this computer from a hosted browser that cannot manage it. Check that the page names the computer and offers no change of the connection.
14. Switch the profile. Check that the connection, the access and the history change and that the devices stay.
15. Repeat steps 1, 6 and 10 in Brazilian Portuguese, in a narrow window and with a screen reader.

Use the terminal delivery scenario for 30 consecutive code reads, the hidden prompt, and the AWS login.
