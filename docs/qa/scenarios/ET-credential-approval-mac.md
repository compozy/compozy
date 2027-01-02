---
id: ET-credential-approval-mac
area: ET
title: Approve a password request on a Mac, a PC or a browser
persona: Théo
journey: J-answer-agent-requests
expected: A person sets up a device in Vault → 1Password and approves a password request above the message box with the system check. The card shows the complete command. A reload keeps the request. A canceled check approves nothing. A lost answer reads the result and never sends the approval again.
entry_points: Vault → 1Password; password request above the message box; attention bell; session list
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-session-permission-dock; RT-web-attention-bell-jump; RT-session-attention-catalog; ET-credential-setup-1password
---

Use a disposable profile, a test vault and synthetic values. Keep values and tokens out of the evidence.

## Set up a device

1. Open Vault before 1Password is connected. Check that **1Password** shows the connection steps and no setup button.
2. Connect the test vault. Check the vault names, the item count and the time of the last check.
3. Open the page at `127.0.0.1`. Check that it asks you to open CompozyOS at `localhost`.
4. Select **Set up this device** at `localhost` on the computer that runs the agents. Cancel the system check. Check that no device appears.
5. Repeat and complete the check. Check that the device can approve immediately.
6. Set up a second device. Check that both screens show the same code. Confirm it from the bell, then repeat from Vault.
7. Start one more setup and select **Not my device**. Check that the other device says that the setup was refused.
8. Let a code expire after 10 minutes. Check that the setup can start again.

## Answer a request

1. Ask an agent to use the test item in a command longer than the card. Check the agent, purpose, fields, destination, folder and computer. Scroll to the end of the command.
2. Reload the page. Open a second window. Check that both show the request.
3. Press Return in the message box when the request arrives. Check that nothing is approved.
4. Cancel the system check. Check that the request stays open.
5. Approve **Once**. Check that the second window shows the result and that the session continues.
6. Approve a second request for a time. Check the note about the session and the end time.
7. Deny a third request.
8. Open five requests in one session. Check the count, **Review**, the scroll area and keyboard order in a short window.
9. Stop the network after the system check. Check that the card reads the result when the connection returns. Check in the history that one approval exists.
10. Open a read-only view of the session. Check that it has no **Approve** and no **Deny**.
11. Change the language to Brazilian Portuguese. Repeat the setup and one approval. Check the text with a screen reader.
12. Select **4 hours** in an open request. Set `credentials.max_grant` to `1h`. Check that the card changes to **Once** and offers no time above **1 hour**.
13. Restart CompozyOS while an agent terminal runs a command with a 1Password reference. Revoke its access. Select **Run again** on the ended terminal.
    Check that the request says **You clicked Run again for a saved command.** and has no text of the agent.
    Open the request from the parent session of a subagent. Check that it says **Asked by you**. Repeat in Brazilian Portuguese.

## Request list failures

Use `TestCredentialRequestFailureLogging` in the HTTP API suite. It covers the request and approver lists.

1. Cancel `GET /api/credentials/requests`. Check for status 499 without an ERROR line.
2. Inject a store error with a synthetic token. Check for status 503 and error code `credential_source_unavailable`.
3. Check that the ERROR line contains the store cause. Check that the log and response omit the token.
4. Repeat for `GET /api/credentials/approvers`. Wrap the store failure with the read operation.

## Desktop app

1. Install the signed app on a Mac. Open **Vault → 1Password** and set up the device. Check that the system check names CompozyOS and that the approval works with Touch ID.
2. Repeat on a Mac without Touch ID. Check that the Mac password or Apple Watch completes the check.
3. Set up a browser on the same Mac. Check that the app and the browser are two devices in the list.
4. Update the app to the next signed version. Check that it approves without a new setup.
5. Open a local build of the app. Check that it starts, says that it can't set up this device, and shows no setup button.
6. Repeat the setup and one approval with Windows Hello in the app on a PC.

## Browsers and systems

1. Repeat one setup and one approval in Safari and in Chrome on a Mac. Include a Mac without Touch ID.
2. Repeat in a browser with Windows Hello on a PC.
3. Set the clock of the device 10 minutes ahead. Check that the card asks you to correct the clock.
4. Open a session of a second computer from a MacBook, through the hosted route and through SSH. Select **Set up** in its password request.
   Compare the code on an iPhone that already approves. Select **Codes match** there. Approve the request with Touch ID on the MacBook.
   Check that the command runs on the second computer.
5. Connect to a computer with an older version of CompozyOS. Check that its sessions and its Vault page work without password requests.
