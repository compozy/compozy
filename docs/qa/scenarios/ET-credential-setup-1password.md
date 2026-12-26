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
6. Create two items with the same name. Confirm that the name fails and each ID selects the correct item.
7. Check the unfiltered Vault list. Confirm that it omits the service account token and its metadata.
8. Compare the generic Vault operations for `credentials` and an unknown namespace. Both must fail identically.
9. Attempt a session environment binding, hook, MCP binding, and extension binding to the protected namespace. Each must fail.
10. Confirm that a managed session cannot connect, replace, or disconnect the source.
11. Replace the connection with an expired token. Repeat with a revoked token and an account without vault access.
12. Confirm that each failure preserves the original revision. Check the connection with `compozy credential source status --check`.
13. Connect an account with write permission. Check the warning. Restore read-only access with another account.
14. Compare `compozy doctor` with the connection status, approval devices, and hosted route for a phone.
15. Disconnect the profile. Confirm that a second profile keeps its connection and access.
16. Delete the disposable profile. Create a profile with the same name. Confirm that it has no connection.

Use the terminal delivery scenario for 30 consecutive code reads, the hidden prompt, and the AWS login.
